package ovh

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/retry"
	"github.com/ovh/go-ovh/ovh"
	"github.com/ovh/terraform-provider-ovh/v2/ovh/ovhwrap"
)

// vpsV1Task is the part of vps.Task, the answer of the API v1 actions of a
// VPS and of GET /vps/{serviceName}/tasks/{id}, read by the resource.
type vpsV1Task struct {
	Id    int64  `json:"id"`
	State string `json:"state"`
	Type  string `json:"type"`
}

// vpsV1Power is the part of GET /vps/{serviceName} read to change the power
// state of a VPS.
type vpsV1Power struct {
	State       string `json:"state"`
	NetbootMode string `json:"netbootMode"` // local or rescue
}

// vpsForbidden tells whether err is a 403 of API v1 whose message contains
// part, case ignored.
func vpsForbidden(err error, part string) bool {
	var apiErr *ovh.APIError
	return errors.As(err, &apiErr) && apiErr.Code == http.StatusForbidden &&
		strings.Contains(strings.ToLower(apiErr.Message), part)
}

// vpsTaskRunning tells whether err is the answer of API v1 while another task
// runs on the VPS: 409, or 403 "Action not available while there are running
// tasks on the VPS", "Action not available while VPS is backuping" or "There
// is already N task(s) occuring" (sic), the answer of the creation of a task.
// Any other 403, such as "Action temporarily disabled for this VPS", "region
// is in maintenance" or a call the key is not granted, is not.
func vpsTaskRunning(err error) bool {
	return vpsAPIStatus(err) == http.StatusConflict ||
		vpsForbidden(err, "running tasks") || vpsForbidden(err, "is backuping") ||
		vpsForbidden(err, "task(s) occuring")
}

// vpsInRescue tells whether err is the answer of API v1 to an action (reboot,
// start, stop) on a VPS booted on the rescue system by OpenStack: 403 "Action
// not available for VPS in netboot mode rescue". API v1 also answers it while
// the VPS leaves the rescue system.
func vpsInRescue(err error) bool {
	return vpsForbidden(err, "netboot mode rescue")
}

// vpsCallRetryingConflict calls call, a call to an API v1 route of a VPS,
// until API v1 no longer answers that another task runs on the VPS
// (vpsTaskRunning). See vpsCallRetrying.
func vpsCallRetryingConflict(ctx context.Context, deadline time.Time, call func() error) error {
	return vpsCallRetrying(ctx, deadline, vpsTaskRunning, call)
}

// vpsCallRetrying calls call, a call to an API v1 route of a VPS, until it
// answers an error retryable does not accept. The call is tried again every
// vpsPollInterval until deadline.
func vpsCallRetrying(ctx context.Context, deadline time.Time, retryable func(error) bool, call func() error) error {
	for {
		err := call()
		if err == nil || !retryable(err) {
			return err
		}
		if time.Now().Add(vpsPollInterval).After(deadline) {
			if vpsInRescue(err) {
				return fmt.Errorf("the VPS is still in rescue mode: %w", err)
			}
			return fmt.Errorf("another task still runs on the VPS: %w", err)
		}
		log.Printf("[INFO] %s, trying again", err)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(vpsPollInterval):
		}
	}
}

// vpsReadTransient tells whether err, the error of a read of API v1 while
// waiting, may pass: a network error, 429 or 5xx. Any other answer of the API,
// such as 401 or 403, ends the wait at once.
func vpsReadTransient(err error) bool {
	var apiErr *ovh.APIError
	if !errors.As(err, &apiErr) {
		return true
	}
	return apiErr.Code == http.StatusTooManyRequests || apiErr.Code >= http.StatusInternalServerError
}

// vpsLastError keeps the last transient error of the reads of a wait, for the
// message of its timeout. The reads run in another goroutine than the wait.
type vpsLastError struct {
	mu  sync.Mutex
	err error
}

func (l *vpsLastError) set(err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.err = err
}

// suffix is the end of the timeout message: the last error, if any.
func (l *vpsLastError) suffix() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.err == nil {
		return ""
	}
	return fmt.Sprintf("; the last read failed with: %s", l.err)
}

// vpsPostAction calls POST endpoint with body (none when nil) and returns the
// task it starts, trying again while another task runs on the VPS
// (vpsTaskRunning).
func vpsPostAction(ctx context.Context, client *ovhwrap.Client, endpoint string, body any, deadline time.Time) (*vpsV1Task, error) {
	return vpsPostActionRetrying(ctx, client, endpoint, body, deadline, vpsTaskRunning)
}

// vpsPostActionRetrying is vpsPostAction, trying again on the errors retryable
// accepts (vpsCallRetrying).
func vpsPostActionRetrying(ctx context.Context, client *ovhwrap.Client, endpoint string, body any, deadline time.Time, retryable func(error) bool) (*vpsV1Task, error) {
	var task vpsV1Task
	err := vpsCallRetrying(ctx, deadline, retryable, func() error {
		task = vpsV1Task{}
		return client.PostWithContext(ctx, endpoint, body, &task)
	})
	if err != nil {
		return nil, fmt.Errorf("calling POST %s: %w", endpoint, err)
	}
	return &task, nil
}

// vpsTaskFailedError is the error of a VPS task that ended in error or was
// cancelled: a final state.
type vpsTaskFailedError struct {
	id       int64
	taskType string
	state    string
}

func (e *vpsTaskFailedError) Error() string {
	return fmt.Sprintf("VPS task %d (%s) ended in state %s", e.id, e.taskType, e.state)
}

// vpsWaitTask waits until deadline for task, started on VPS id, to end, then
// for the VPS to leave its transitional states. A task API v1 no longer knows
// (404) has ended. A task that ends in error or cancelled is an error; any
// other state, or a transient failure to read the task (vpsReadTransient),
// keeps the wait going, and another failure ends it with the API error. A
// task that ended in error or cancelled is a *vpsTaskFailedError.
func vpsWaitTask(ctx context.Context, client *ovhwrap.Client, id string, task *vpsV1Task, deadline time.Time) error {
	endpoint := "/vps/" + url.PathEscape(id) + "/tasks/" + url.PathEscape(strconv.FormatInt(task.Id, 10))
	var last vpsLastError
	conf := &retry.StateChangeConf{
		Pending: []string{"pending"},
		Target:  []string{"done"},
		Refresh: func() (any, string, error) {
			var current vpsV1Task
			err := client.GetWithContext(ctx, endpoint, &current)
			switch {
			case vpsAPIStatus(err) == http.StatusNotFound:
				return task, "done", nil
			case err != nil && !vpsReadTransient(err):
				return nil, "", fmt.Errorf("calling GET %s: %w", endpoint, err)
			case err != nil:
				log.Printf("[WARN] VPS %s: calling GET %s: %s", id, endpoint, err)
				last.set(err)
				return task, "pending", nil
			}
			switch current.State {
			case "done":
				return &current, "done", nil
			case "error", "cancelled":
				return nil, "", &vpsTaskFailedError{id: task.Id, taskType: task.Type, state: current.State}
			}
			return &current, "pending", nil
		},
		Timeout:      time.Until(deadline),
		Delay:        vpsPollDelay,
		PollInterval: vpsPollInterval,
	}
	if _, err := conf.WaitForStateContext(ctx); err != nil {
		var timeout *retry.TimeoutError
		if errors.As(err, &timeout) {
			return fmt.Errorf("waiting for VPS task %d (%s): %w%s", task.Id, task.Type, err, last.suffix())
		}
		return err
	}

	if err := vpsWaitReady(ctx, client, id, time.Until(deadline)); err != nil {
		return fmt.Errorf("waiting for VPS %s after its task %d (%s): %w", id, task.Id, task.Type, err)
	}
	return nil
}

// vpsCronPattern matches the cron expressions API v1 can apply: daily, at a
// minute ("M H * * *", UTC), written as GET reads them back, without leading
// zeros.
var vpsCronPattern = regexp.MustCompile(`^([0-9]|[1-5][0-9]) ([0-9]|1[0-9]|2[0-3]) \* \* \*$`)

// vpsScheduleFromCron converts the cron expression of the API v2 contract
// ("M H * * *") to the API v1 automated backup schedule ("HH:MM:SS", UTC).
// It is the inverse of vpsCronFromV1Schedule.
func vpsScheduleFromCron(cron string) (string, error) {
	match := vpsCronPattern.FindStringSubmatch(cron)
	if match == nil {
		return "", fmt.Errorf("invalid automated backup cron %q, expected \"M H * * *\" with M from 0 to 59 and H from 0 to 23", cron)
	}
	// The pattern only matches numbers.
	minute, _ := strconv.Atoi(match[1])
	hour, _ := strconv.Atoi(match[2])
	return fmt.Sprintf("%02d:%02d:00", hour, minute), nil
}

// vpsImageIdForName returns the id of the image named name among the images
// VPS id can be installed from. When none has this name, imageId is empty and
// names lists the names of the available images, sorted.
func vpsImageIdForName(ctx context.Context, client *ovhwrap.Client, id, name string) (imageId string, names []string, err error) {
	images, err := vpsAvailableImages(ctx, client, id)
	if err != nil {
		return "", nil, err
	}
	for _, image := range images {
		if image.Name == name {
			return image.Id, nil, nil
		}
		names = append(names, image.Name)
	}
	slices.Sort(names)
	return "", names, nil
}

// vpsAvailableImages reads the images VPS id can be installed from,
// vpsV1ListParallelism at once, in the order of GET images/available.
func vpsAvailableImages(ctx context.Context, client *ovhwrap.Client, id string) ([]vpsV1Image, error) {
	var ids []string
	endpoint := "/vps/" + url.PathEscape(id) + "/images/available"
	if err := client.GetWithContext(ctx, endpoint, &ids); err != nil {
		return nil, fmt.Errorf("calling GET %s: %w", endpoint, err)
	}

	images := make([]vpsV1Image, len(ids))
	errs := make([]error, len(ids))
	slots := make(chan struct{}, vpsV1ListParallelism)
	var wg sync.WaitGroup
	for i, imageId := range ids {
		slots <- struct{}{}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			endpoint := endpoint + "/" + url.PathEscape(imageId)
			if err := client.GetWithContext(ctx, endpoint, &images[i]); err != nil {
				errs[i] = fmt.Errorf("calling GET %s: %w", endpoint, err)
			}
		}()
	}
	wg.Wait()

	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return images, nil
}

// vpsSetPowerState brings VPS id to the power state target (ACTIVE, SHUTOFF
// or RESCUE) and waits until deadline for each task it starts, then, when it
// started one, for API v1 to read the target state (vpsWaitPowerState).
//
// API v1 boots a VPS on the rescue system through its netboot mode, with two
// kinds of VPS that no field of API v1 tells apart:
//   - on the former VPS, the netboot mode only applies at the next boot;
//   - on the VPS run by OpenStack, the change of the netboot mode is itself a
//     task that boots the VPS on the rescue system (rescue), even when it is
//     stopped, or back on its disk (unrescue). While the VPS runs on the
//     rescue system or leaves it, API v1 refuses its actions with 403
//     "Action not available for VPS in netboot mode rescue" (vpsInRescue).
//
// One way serves both: a VPS whose netboot mode changes, or that runs on
// another system than the target one, is rebooted, or started when stopped.
// For RESCUE, the refusal of this action tells that the VPS already runs on
// the rescue system. For another target, the action is tried again until the
// VPS has left it, like while another task runs: a VPS run by OpenStack that
// leaves RESCUE for ACTIVE is thus rebooted once more than it needs, which is
// accepted since the two kinds cannot be told apart. A VPS stopped for SHUTOFF
// gets the local netboot mode back, so that it next starts on its disk.
//
// On the VPS run by OpenStack, API v1 reads the state and the netboot mode from
// a cache of up to 3 minutes, which only its actions refresh: hence the wait
// for API v1 to read the target state.
func vpsSetPowerState(ctx context.Context, client *ovhwrap.Client, id, target string, deadline time.Time) error {
	netboot := "local"
	switch target {
	case "ACTIVE", "SHUTOFF":
	case "RESCUE":
		netboot = "rescue"
	default:
		return fmt.Errorf("cannot bring VPS %s to the power state %q", id, target)
	}

	base := "/vps/" + url.PathEscape(id)
	var vps vpsV1Power
	if err := client.GetWithContext(ctx, base, &vps); err != nil {
		return fmt.Errorf("calling GET %s: %w", base, err)
	}

	changed := false
	if vps.NetbootMode != netboot {
		body := struct {
			NetbootMode string `json:"netbootMode"`
		}{netboot}
		err := vpsCallRetryingConflict(ctx, deadline, func() error { return client.PutWithContext(ctx, base, body, nil) })
		if err != nil {
			return fmt.Errorf("calling PUT %s: %w", base, err)
		}
		changed = true
	}

	var action string
	switch {
	case target == "SHUTOFF":
		if vps.State != "stopped" {
			action = "stop"
		}
	case vps.State == "stopped":
		action = "start"
	case changed || (vps.State == "rescued") != (target == "RESCUE"):
		// Also when the netboot mode is already the right one but the VPS has
		// not booted on it yet.
		action = "reboot"
	}
	if action == "" {
		return nil
	}

	retryable := vpsTaskRunning
	if target != "RESCUE" {
		retryable = func(err error) bool { return vpsTaskRunning(err) || vpsInRescue(err) }
	}
	task, err := vpsPostActionRetrying(ctx, client, base+"/"+action, nil, deadline, retryable)
	switch {
	case target == "RESCUE" && vpsInRescue(err):
		// Booted on the rescue system by the change of the netboot mode: no
		// action to wait for.
		log.Printf("[INFO] VPS %s runs on the rescue system: %s", id, err)
		return vpsWaitPowerState(ctx, client, id, target, deadline)
	case err != nil:
		return err
	}
	if err := vpsWaitTask(ctx, client, id, task, deadline); err != nil {
		return err
	}
	return vpsWaitPowerState(ctx, client, id, target, deadline)
}

// vpsWaitPowerState waits until deadline for GET /vps/{serviceName} to read
// VPS id in the power state target, as vpsPowerStatesFromV1 maps its state.
// The state API v1 reads lags behind the tasks: after a stop task is done, it
// can read "running" for more than a minute. A transient failure to read the
// VPS (vpsReadTransient) keeps the wait going, and another failure ends it
// with the API error. When deadline passes first, the error tells the state
// API v1 still reads, and the last failure to read it.
func vpsWaitPowerState(ctx context.Context, client *ovhwrap.Client, id, target string, deadline time.Time) error {
	endpoint := "/vps/" + url.PathEscape(id)
	var (
		mu      sync.Mutex
		last    string // The state API v1 read last, empty before the first read.
		lastErr vpsLastError
	)
	conf := &retry.StateChangeConf{
		Pending: []string{"pending"},
		Target:  []string{"reached"},
		Refresh: func() (any, string, error) {
			var vps vpsV1Power
			if err := client.GetWithContext(ctx, endpoint, &vps); err != nil {
				if !vpsReadTransient(err) {
					return nil, "", fmt.Errorf("calling GET %s: %w", endpoint, err)
				}
				log.Printf("[WARN] VPS %s: calling GET %s: %s", id, endpoint, err)
				lastErr.set(err)
				return vps, "pending", nil
			}
			mu.Lock()
			last = vps.State
			mu.Unlock()
			if _, current := vpsPowerStatesFromV1(vps.State); current == target {
				return vps, "reached", nil
			}
			return vps, "pending", nil
		},
		Timeout:      time.Until(deadline),
		Delay:        vpsPollDelay,
		PollInterval: vpsPollInterval,
	}
	_, err := conf.WaitForStateContext(ctx)
	var timeout *retry.TimeoutError
	switch {
	case err == nil:
		return nil
	case !errors.As(err, &timeout):
		return fmt.Errorf("waiting for VPS %s to reach the power state %s: %w", id, target, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if last == "" {
		return fmt.Errorf("VPS %s did not reach the power state %s: API v1 could not read its state%s", id, target, lastErr.suffix())
	}
	return fmt.Errorf("VPS %s did not reach the power state %s: API v1 still reads its state as %q%s", id, target, last, lastErr.suffix())
}
