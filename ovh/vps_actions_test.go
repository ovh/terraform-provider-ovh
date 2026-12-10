package ovh

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ovh/go-ovh/ovh"
)

// vpsTestActions records the action requests of the fake API ("METHOD path",
// then the body when there is one), in the order they arrive.
type vpsTestActions struct {
	mu       sync.Mutex
	requests []string
}

func (a *vpsTestActions) add(request string, body []byte) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(body) > 0 {
		request += " " + string(body)
	}
	a.requests = append(a.requests, request)
}

func (a *vpsTestActions) list() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.requests)
}

// serveActions answers the action routes of the VPS: PUT /vps/{sn} (void),
// and POST start, stop, reboot, rebuild and automatedBackup/reschedule, each
// with a task done at once, whose effect GET then reads. It returns the record
// of these requests.
func (a *vpsTestAPI) serveActions() *vpsTestActions {
	actions := &vpsTestActions{}
	a.handle("PUT "+vpsTestBase, func(body []byte) any {
		actions.add("PUT "+vpsTestBase, body)
		var fields map[string]any
		_ = json.Unmarshal(body, &fields)
		a.change(vpsTestBase, func(vps map[string]any) { maps.Copy(vps, fields) })
		return nil
	})
	boot := func(vps map[string]any) {
		vps["state"] = "running"
		if vps["netbootMode"] == "rescue" {
			vps["state"] = "rescued"
		}
	}
	taskId := int64(100)
	for _, action := range []struct {
		path, taskType string
		effect         func(body map[string]any)
	}{
		{"/start", "startVm", func(map[string]any) { a.change(vpsTestBase, boot) }},
		{"/stop", "stopVm", func(map[string]any) {
			a.change(vpsTestBase, func(vps map[string]any) { vps["state"] = "stopped" })
		}},
		{"/reboot", "rebootVm", func(map[string]any) { a.change(vpsTestBase, boot) }},
		{"/rebuild", "reinstallVm", func(body map[string]any) {
			available, _ := a.get(vpsTestBase + "/images/available/" + fmt.Sprint(body["imageId"])).(map[string]any)
			// A reinstalled VPS runs, on its disk.
			a.change(vpsTestBase, func(vps map[string]any) { vps["state"] = "running" })
			a.change(vpsTestBase+"/images/current", func(image map[string]any) {
				image["id"] = body["imageId"]
				image["name"] = available["name"]
			})
		}},
		{"/automatedBackup/reschedule", "rescheduleAutoBackup", func(body map[string]any) {
			a.change(vpsTestBase+"/automatedBackup", func(backup map[string]any) { backup["schedule"] = body["schedule"] })
		}},
	} {
		taskId++
		id := taskId
		a.handle("POST "+vpsTestBase+action.path, func(body []byte) any {
			actions.add("POST "+vpsTestBase+action.path, body)
			var fields map[string]any
			_ = json.Unmarshal(body, &fields)
			action.effect(fields)
			return a.serveTask(id, action.taskType, "done")
		})
	}
	return actions
}

// lagState makes GET /vps/{sn} read the state of the VPS late, as API v1
// does after a task: after the state changes, the next lag GET still read the
// former one. It returns the state GET read last.
func (a *vpsTestAPI) lagState(lag int) func() string {
	var mu sync.Mutex
	stored, _ := a.get(vpsTestBase).(map[string]any)
	shown, late := fmt.Sprint(stored["state"]), 0
	a.handle("GET "+vpsTestBase, func([]byte) any {
		stored, _ := a.get(vpsTestBase).(map[string]any)
		vps := maps.Clone(stored)
		mu.Lock()
		defer mu.Unlock()
		if state := fmt.Sprint(vps["state"]); state == shown {
			late = 0
		} else if late++; late > lag {
			shown, late = state, 0
		}
		vps["state"] = shown
		return vps
	})
	return func() string {
		mu.Lock()
		defer mu.Unlock()
		return shown
	}
}

// The 403 of API v1 that tell a VPS run by OpenStack is busy.
var (
	vpsTestRunningTasks = vpsTestStatus{code: http.StatusForbidden, message: "Action not available while there are running tasks on the VPS"}
	vpsTestInRescue     = vpsTestStatus{code: http.StatusForbidden, message: "Action not available for VPS in netboot mode rescue"}
	// The answer of the creation of a task while another one runs, with the
	// spelling of API v1.
	vpsTestTaskOccuring = vpsTestStatus{code: http.StatusForbidden, message: "There is already 1 task(s) occuring"}
	vpsTestDisabled     = vpsTestStatus{code: http.StatusForbidden, message: "Action temporarily disabled for this VPS"}
)

// refuse makes request (one of serveActions) answer refusals in turn, each
// recorded in actions, then answer as before.
func (a *vpsTestAPI) refuse(actions *vpsTestActions, request string, refusals ...vpsTestStatus) {
	a.mu.Lock()
	next := a.handlers[request]
	a.mu.Unlock()
	var mu sync.Mutex
	calls := 0
	a.handle(request, func(body []byte) any {
		mu.Lock()
		calls++
		n := calls
		mu.Unlock()
		if n <= len(refusals) {
			actions.add(request, body)
			return refusals[n-1]
		}
		return next(body)
	})
}

// get returns the response stored under path, nil when there is none.
func (a *vpsTestAPI) get(path string) any {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.responses[path]
}

// change applies fn to a copy of the object stored under path, and stores the
// copy. An object not stored yet starts empty.
func (a *vpsTestAPI) change(path string, fn func(map[string]any)) {
	a.mu.Lock()
	defer a.mu.Unlock()
	stored, _ := a.responses[path].(map[string]any)
	changed := maps.Clone(stored)
	if changed == nil {
		changed = map[string]any{}
	}
	fn(changed)
	a.responses[path] = changed
}

// serveTask serves task id under GET /vps/{sn}/tasks/{id} in the given state,
// and returns it as a POST answers it (in state todo).
func (a *vpsTestAPI) serveTask(id int64, taskType, state string) map[string]any {
	a.set(vpsTestTaskPath(id), map[string]any{"id": id, "type": taskType, "state": state, "progress": 100, "date": "2026-11-27T10:00:00+01:00"})
	return map[string]any{"id": id, "type": taskType, "state": "todo", "progress": 0, "date": "2026-11-27T10:00:00+01:00"}
}

func vpsTestTaskPath(id int64) string {
	return vpsTestBase + "/tasks/" + strconv.FormatInt(id, 10)
}

// vpsTestClient starts the fake API with fast polls and returns its client.
func vpsTestClient(t *testing.T, api *vpsTestAPI) *Config {
	t.Helper()
	vpsTestFastPolls(t)
	return api.config(t)
}

func TestVPSPostActionRetriesConflict(t *testing.T) {
	t.Run("conflict then task", func(t *testing.T) {
		api := newVPSTestAPI()
		calls := 0
		api.handle("POST "+vpsTestBase+"/reboot", func([]byte) any {
			calls++
			if calls <= 2 {
				return vpsTestStatus{code: http.StatusConflict, message: "A task is already running"}
			}
			return map[string]any{"id": 42, "type": "rebootVm", "state": "todo"}
		})
		config := vpsTestClient(t, api)

		task, err := vpsPostAction(context.Background(), config.OVHClient, "/vps/"+vpsTestId+"/reboot", nil, time.Now().Add(time.Minute))
		if err != nil {
			t.Fatalf("unexpected error: %s", err)
		}
		if got := api.count("POST " + vpsTestBase + "/reboot"); got != 3 {
			t.Errorf("got %d calls, want 3", got)
		}
		if task.Id != 42 || task.Type != "rebootVm" || task.State != "todo" {
			t.Errorf("got task %+v", *task)
		}
	})

	t.Run("conflict until the deadline", func(t *testing.T) {
		api := newVPSTestAPI()
		api.handle("POST "+vpsTestBase+"/reboot", func([]byte) any {
			return vpsTestStatus{code: http.StatusConflict, message: "A task is already running"}
		})
		config := vpsTestClient(t, api)

		_, err := vpsPostAction(context.Background(), config.OVHClient, "/vps/"+vpsTestId+"/reboot", nil, time.Now().Add(50*time.Millisecond))
		if err == nil || !strings.Contains(err.Error(), "409") {
			t.Fatalf("got error %v, want one with 409", err)
		}
	})

	// API v1 also answers 403 while another task runs on the VPS, as after the
	// change of the netboot mode, or while it is backed up.
	for name, refusal := range map[string]vpsTestStatus{
		"running tasks then task": vpsTestRunningTasks,
		"backuping then task":     {code: http.StatusForbidden, message: "Action not available while VPS is backuping"},
		"task occuring then task": vpsTestTaskOccuring,
	} {
		t.Run(name, func(t *testing.T) {
			api := newVPSTestAPI()
			calls := 0
			api.handle("POST "+vpsTestBase+"/reboot", func([]byte) any {
				calls++
				if calls == 1 {
					return refusal
				}
				return map[string]any{"id": 42, "type": "rebootVm", "state": "todo"}
			})
			config := vpsTestClient(t, api)

			task, err := vpsPostAction(context.Background(), config.OVHClient, "/vps/"+vpsTestId+"/reboot", nil, time.Now().Add(time.Minute))
			if err != nil {
				t.Fatalf("unexpected error: %s", err)
			}
			if got := api.count("POST " + vpsTestBase + "/reboot"); got != 2 {
				t.Errorf("got %d calls, want 2", got)
			}
			if task.Id != 42 {
				t.Errorf("got task %+v", *task)
			}
		})
	}

	// Any other 403 is an error at once.
	for name, message := range map[string]string{
		"not granted":           "This call has not been granted",
		"temporarily disabled":  "Action temporarily disabled for this VPS",
		"region in maintenance": "region is in maintenance",
	} {
		t.Run(name, func(t *testing.T) {
			api := newVPSTestAPI()
			api.handle("POST "+vpsTestBase+"/reboot", func([]byte) any {
				return vpsTestStatus{code: http.StatusForbidden, message: message}
			})
			config := vpsTestClient(t, api)

			_, err := vpsPostAction(context.Background(), config.OVHClient, "/vps/"+vpsTestId+"/reboot", nil, time.Now().Add(time.Minute))
			if err == nil || !strings.Contains(err.Error(), "403") {
				t.Fatalf("got error %v, want one with 403", err)
			}
			if got := api.count("POST " + vpsTestBase + "/reboot"); got != 1 {
				t.Errorf("got %d calls, want 1", got)
			}
		})
	}

	t.Run("other error", func(t *testing.T) {
		api := newVPSTestAPI()
		api.handle("POST "+vpsTestBase+"/reboot", func([]byte) any {
			return vpsTestStatus{code: http.StatusBadRequest, message: "Invalid"}
		})
		config := vpsTestClient(t, api)

		_, err := vpsPostAction(context.Background(), config.OVHClient, "/vps/"+vpsTestId+"/reboot", nil, time.Now().Add(time.Minute))
		if err == nil || !strings.Contains(err.Error(), "400") {
			t.Fatalf("got error %v, want one with 400", err)
		}
		if got := api.count("POST " + vpsTestBase + "/reboot"); got != 1 {
			t.Errorf("got %d calls, want 1", got)
		}
	})
}

func TestVPSWaitTask(t *testing.T) {
	task := &vpsV1Task{Id: 7, Type: "reinstallVm", State: "todo"}
	sequence := func(api *vpsTestAPI, answers ...any) {
		calls := 0
		api.handle("GET "+vpsTestTaskPath(7), func([]byte) any {
			answer := answers[min(calls, len(answers)-1)]
			calls++
			if state, ok := answer.(string); ok {
				return map[string]any{"id": 7, "type": "reinstallVm", "state": state}
			}
			return answer
		})
	}

	for name, tc := range map[string]struct {
		answers  []any
		wantErr  []string
		deadline time.Duration // a minute when zero
		gets     int           // GET of the task, any number when zero
	}{
		"doing then done":   {answers: []any{"doing", "done"}},
		"not found":         {answers: []any{vpsTestStatus{code: http.StatusNotFound, message: "The requested object (id = 7) does not exist"}}},
		"error":             {answers: []any{"doing", "error"}, wantErr: []string{"reinstallVm", "error"}},
		"cancelled":         {answers: []any{"cancelled"}, wantErr: []string{"reinstallVm", "cancelled"}},
		"bad gateway":       {answers: []any{vpsTestStatus{code: http.StatusBadGateway, message: "Bad gateway"}, "done"}},
		"too many requests": {answers: []any{vpsTestStatus{code: http.StatusTooManyRequests, message: "Too many requests"}, "done"}},
		// Not transient: the wait ends at once, with the API error.
		"forbidden": {
			answers: []any{vpsTestStatus{code: http.StatusForbidden, message: "This call has not been granted"}},
			wantErr: []string{"/tasks/7", "403", "This call has not been granted"}, gets: 1,
		},
		// The timeout tells the last failure to read the task.
		"unavailable until the deadline": {
			answers:  []any{vpsTestStatus{code: http.StatusServiceUnavailable, message: "Service unavailable"}},
			wantErr:  []string{"reinstallVm", "the last read failed with", "503", "Service unavailable"},
			deadline: 50 * time.Millisecond,
		},
	} {
		t.Run(name, func(t *testing.T) {
			api := newVPSTestAPI()
			sequence(api, tc.answers...)
			config := vpsTestClient(t, api)
			deadline := time.Minute
			if tc.deadline != 0 {
				deadline = tc.deadline
			}

			err := vpsWaitTask(context.Background(), config.OVHClient, vpsTestId, task, time.Now().Add(deadline))
			if got := api.count("GET " + vpsTestTaskPath(7)); tc.gets != 0 && got != tc.gets {
				t.Errorf("task read %d times, want %d", got, tc.gets)
			}
			if tc.wantErr == nil {
				if err != nil {
					t.Fatalf("unexpected error: %s", err)
				}
				if api.count("GET "+vpsTestBase) == 0 {
					t.Error("the state of the VPS was not checked after the task")
				}
				return
			}
			if err == nil {
				t.Fatalf("got no error, want one with %q", tc.wantErr)
			}
			for _, want := range tc.wantErr {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("got error %q, want one with %q", err, want)
				}
			}
		})
	}
}

// The wait for the power state stops at once on an error that is not
// transient, and its timeout tells the last failure to read the VPS.
func TestVPSWaitPowerStateReadErrors(t *testing.T) {
	for name, tc := range map[string]struct {
		answer   vpsTestStatus
		deadline time.Duration
		wantErr  []string
		gets     int // any number when zero
	}{
		"forbidden": {
			answer: vpsTestStatus{code: http.StatusForbidden, message: "This call has not been granted"}, deadline: time.Minute,
			wantErr: []string{"SHUTOFF", "403", "This call has not been granted"}, gets: 1,
		},
		"unavailable until the deadline": {
			answer: vpsTestStatus{code: http.StatusServiceUnavailable, message: "Service unavailable"}, deadline: 50 * time.Millisecond,
			wantErr: []string{"did not reach the power state SHUTOFF", "could not read its state", "the last read failed with", "503"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			api := newVPSTestAPI()
			api.handle("GET "+vpsTestBase, func([]byte) any { return tc.answer })
			config := vpsTestClient(t, api)

			err := vpsWaitPowerState(context.Background(), config.OVHClient, vpsTestId, "SHUTOFF", time.Now().Add(tc.deadline))
			if err == nil {
				t.Fatalf("got no error, want one with %q", tc.wantErr)
			}
			for _, want := range tc.wantErr {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("got error %q, want one with %q", err, want)
				}
			}
			if got := api.count("GET " + vpsTestBase); tc.gets != 0 && got != tc.gets {
				t.Errorf("VPS read %d times, want %d", got, tc.gets)
			}
		})
	}
}

// At the deadline, the error tells why the call was refused.
func TestVPSCallRetryingDeadline(t *testing.T) {
	for name, tc := range map[string]struct {
		refusal *ovh.APIError
		want    string
	}{
		"in rescue":     {&ovh.APIError{Code: http.StatusForbidden, Message: "Action not available for VPS in netboot mode rescue"}, "the VPS is still in rescue mode"},
		"running tasks": {&ovh.APIError{Code: http.StatusForbidden, Message: "Action not available while there are running tasks on the VPS"}, "another task still runs on the VPS"},
	} {
		t.Run(name, func(t *testing.T) {
			vpsTestFastPolls(t)
			retryable := func(err error) bool { return vpsTaskRunning(err) || vpsInRescue(err) }
			err := vpsCallRetrying(context.Background(), time.Now().Add(20*time.Millisecond), retryable, func() error { return tc.refusal })
			if err == nil || !strings.HasPrefix(err.Error(), tc.want) || !errors.Is(err, error(tc.refusal)) {
				t.Errorf("got error %v, want one starting with %q and wrapping the refusal", err, tc.want)
			}
		})
	}
}

func TestVPSScheduleFromCron(t *testing.T) {
	for cron, want := range map[string]string{
		"0 2 * * *":   "02:00:00",
		"30 23 * * *": "23:30:00",
		"5 0 * * *":   "00:05:00",
	} {
		got, err := vpsScheduleFromCron(cron)
		if err != nil {
			t.Errorf("%q: unexpected error: %s", cron, err)
		}
		if got != want {
			t.Errorf("%q: got %q, want %q", cron, got, want)
		}
		// vpsCronFromV1Schedule is its inverse.
		if back, err := vpsCronFromV1Schedule(got); err != nil || back != cron {
			t.Errorf("%q: vpsCronFromV1Schedule(%q) = %q, %v", cron, got, back, err)
		}
	}
	for _, cron := range []string{"0 2 * * 1", "60 2 * * *", "0 24 * * *", "0 2 * *", "*/5 2 * * *", ""} {
		if got, err := vpsScheduleFromCron(cron); err == nil {
			t.Errorf("%q: got %q, want an error", cron, got)
		}
	}
}

func TestVPSImageIdForName(t *testing.T) {
	api := newVPSTestAPI()
	images := map[string]string{
		"id-debian-12": "Debian 12",
		"id-ubuntu-24": "Ubuntu 24.04",
		"id-alma-9":    "AlmaLinux 9",
	}
	ids := make([]string, 0, len(images))
	for id, name := range images {
		ids = append(ids, id)
		api.set(vpsTestBase+"/images/available/"+id, map[string]any{"id": id, "name": name})
	}
	api.set(vpsTestBase+"/images/available", ids)
	config := vpsTestClient(t, api)

	imageId, names, err := vpsImageIdForName(context.Background(), config.OVHClient, vpsTestId, "Ubuntu 24.04")
	if err != nil {
		t.Fatalf("unexpected error: %s", err)
	}
	if imageId != "id-ubuntu-24" {
		t.Errorf("got image id %q, want id-ubuntu-24", imageId)
	}

	imageId, names, err = vpsImageIdForName(context.Background(), config.OVHClient, vpsTestId, "Windows")
	if err != nil {
		t.Fatalf("unexpected error: %s", err)
	}
	if imageId != "" {
		t.Errorf("got image id %q, want none", imageId)
	}
	if want := []string{"AlmaLinux 9", "Debian 12", "Ubuntu 24.04"}; !slices.Equal(names, want) {
		t.Errorf("got names %q, want %q", names, want)
	}
}

func TestVPSSetPowerState(t *testing.T) {
	for _, tc := range []struct {
		state, netboot, target string
		want                   []string
	}{
		{"running", "local", "SHUTOFF", []string{"POST /stop"}},
		{"stopped", "local", "ACTIVE", []string{"POST /start"}},
		{"running", "local", "RESCUE", []string{`PUT {"netbootMode":"rescue"}`, "POST /reboot"}},
		{"stopped", "local", "RESCUE", []string{`PUT {"netbootMode":"rescue"}`, "POST /start"}},
		{"rescued", "rescue", "ACTIVE", []string{`PUT {"netbootMode":"local"}`, "POST /reboot"}},
		{"rescued", "rescue", "SHUTOFF", []string{`PUT {"netbootMode":"local"}`, "POST /stop"}},
		{"running", "local", "ACTIVE", nil},
		{"rescued", "local", "ACTIVE", []string{"POST /reboot"}},
		{"running", "rescue", "RESCUE", []string{"POST /reboot"}},
	} {
		t.Run(tc.state+" "+tc.netboot+" to "+tc.target, func(t *testing.T) {
			api := newVPSTestAPI()
			api.set(vpsTestBase, map[string]any{"name": vpsTestId, "displayName": "web-01", "state": tc.state, "netbootMode": tc.netboot})
			actions := api.serveActions()
			// The task is done two GET before API v1 reads its effect.
			read := api.lagState(2)
			config := vpsTestClient(t, api)

			if err := vpsSetPowerState(context.Background(), config.OVHClient, vpsTestId, tc.target, time.Now().Add(time.Minute)); err != nil {
				t.Fatalf("unexpected error: %s", err)
			}
			if _, current := vpsPowerStatesFromV1(read()); current != tc.target {
				t.Errorf("returned while API v1 reads the state %q, want the power state %s", read(), tc.target)
			}

			var got []string
			for _, request := range actions.list() {
				request = strings.Replace(request, vpsTestBase, "", 1)
				request = strings.Replace(request, "PUT  ", "PUT ", 1)
				got = append(got, request)
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("got requests %q, want %q", got, tc.want)
			}
		})
	}

	t.Run("unknown target", func(t *testing.T) {
		api := newVPSTestAPI()
		actions := api.serveActions()
		config := vpsTestClient(t, api)

		if err := vpsSetPowerState(context.Background(), config.OVHClient, vpsTestId, "UNKNOWN", time.Now().Add(time.Minute)); err == nil {
			t.Fatal("got no error for the target UNKNOWN")
		}
		if got := actions.list(); len(got) != 0 {
			t.Errorf("got requests %q, want none", got)
		}
	})

	// The stop task is done, but API v1 still reads the VPS running at the
	// deadline.
	t.Run("state not reached", func(t *testing.T) {
		api := newVPSTestAPI()
		actions := api.serveActions()
		api.handle("POST "+vpsTestBase+"/stop", func(body []byte) any {
			actions.add("POST "+vpsTestBase+"/stop", body)
			return api.serveTask(102, "stopVm", "done")
		})
		config := vpsTestClient(t, api)

		err := vpsSetPowerState(context.Background(), config.OVHClient, vpsTestId, "SHUTOFF", time.Now().Add(200*time.Millisecond))
		if err == nil {
			t.Fatal("got no error while API v1 still reads the VPS running")
		}
		for _, want := range []string{vpsTestId, "SHUTOFF", `"running"`} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("error %q does not name %s", err, want)
			}
		}
		if got, want := actions.list(), []string{"POST " + vpsTestBase + "/stop"}; !slices.Equal(got, want) {
			t.Errorf("got requests %q, want %q", got, want)
		}
	})
}

// On a VPS run by OpenStack, the change of the netboot mode boots the VPS on
// the rescue system, or back on its disk, and API v1 refuses the actions with
// 403 while the VPS runs on the rescue system or leaves it.
func TestVPSSetPowerStateOpenStack(t *testing.T) {
	for _, tc := range []struct {
		name, state, netboot, target string
		action                       string
		refusals                     []vpsTestStatus
		want                         []string
		wantErr                      bool
	}{
		{
			name: "running to RESCUE", state: "running", netboot: "local", target: "RESCUE",
			action: "/reboot", refusals: []vpsTestStatus{vpsTestInRescue},
			want: []string{`PUT {"netbootMode":"rescue"}`, "POST /reboot"},
		},
		{
			name: "stopped to RESCUE", state: "stopped", netboot: "local", target: "RESCUE",
			action: "/start", refusals: []vpsTestStatus{vpsTestRunningTasks, vpsTestInRescue},
			want: []string{`PUT {"netbootMode":"rescue"}`, "POST /start", "POST /start"},
		},
		{
			name: "stopped to RESCUE, task occuring", state: "stopped", netboot: "local", target: "RESCUE",
			action: "/start", refusals: []vpsTestStatus{vpsTestTaskOccuring, vpsTestInRescue},
			want: []string{`PUT {"netbootMode":"rescue"}`, "POST /start", "POST /start"},
		},
		{
			name: "rescued to ACTIVE", state: "rescued", netboot: "rescue", target: "ACTIVE",
			action: "/reboot", refusals: []vpsTestStatus{vpsTestInRescue},
			want: []string{`PUT {"netbootMode":"local"}`, "POST /reboot", "POST /reboot"},
		},
		{
			name: "rescued to SHUTOFF", state: "rescued", netboot: "rescue", target: "SHUTOFF",
			action: "/stop", refusals: []vpsTestStatus{vpsTestInRescue},
			want: []string{`PUT {"netbootMode":"local"}`, "POST /stop", "POST /stop"},
		},
		{
			name: "actions disabled", state: "running", netboot: "local", target: "SHUTOFF",
			action: "/stop", refusals: []vpsTestStatus{vpsTestDisabled},
			want: []string{"POST /stop"}, wantErr: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := newVPSTestAPI()
			api.set(vpsTestBase, map[string]any{"name": vpsTestId, "displayName": "web-01", "state": tc.state, "netbootMode": tc.netboot})
			actions := api.serveActions()
			// The change of the netboot mode boots the VPS on the rescue system,
			// or back on its disk.
			api.handle("PUT "+vpsTestBase, func(body []byte) any {
				actions.add("PUT "+vpsTestBase, body)
				var fields map[string]any
				_ = json.Unmarshal(body, &fields)
				api.change(vpsTestBase, func(vps map[string]any) {
					maps.Copy(vps, fields)
					vps["state"] = "running"
					if fields["netbootMode"] == "rescue" {
						vps["state"] = "rescued"
					}
				})
				return nil
			})
			api.refuse(actions, "POST "+vpsTestBase+tc.action, tc.refusals...)
			read := api.lagState(1)
			config := vpsTestClient(t, api)

			err := vpsSetPowerState(context.Background(), config.OVHClient, vpsTestId, tc.target, time.Now().Add(time.Minute))
			switch {
			case tc.wantErr && (err == nil || !strings.Contains(err.Error(), "403")):
				t.Fatalf("got error %v, want one with 403", err)
			case !tc.wantErr && err != nil:
				t.Fatalf("unexpected error: %s", err)
			case !tc.wantErr:
				if _, current := vpsPowerStatesFromV1(read()); current != tc.target {
					t.Errorf("returned while API v1 reads the state %q, want the power state %s", read(), tc.target)
				}
			}

			var got []string
			for _, request := range actions.list() {
				request = strings.Replace(request, vpsTestBase, "", 1)
				request = strings.Replace(request, "PUT  ", "PUT ", 1)
				got = append(got, request)
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("got requests %q, want %q", got, tc.want)
			}
		})
	}
}

// API v1 answers 409 while another task runs on the VPS: the change of the
// netboot mode is tried again.
func TestVPSSetPowerStateRetriesConflict(t *testing.T) {
	api := newVPSTestAPI()
	actions := api.serveActions()
	calls := 0
	api.handle("PUT "+vpsTestBase, func(body []byte) any {
		calls++
		if calls == 1 {
			return vpsTestStatus{code: http.StatusConflict, message: "A task is already running"}
		}
		actions.add("PUT "+vpsTestBase, body)
		api.change(vpsTestBase, func(vps map[string]any) { vps["netbootMode"] = "rescue" })
		return nil
	})
	config := vpsTestClient(t, api)

	if err := vpsSetPowerState(context.Background(), config.OVHClient, vpsTestId, "RESCUE", time.Now().Add(time.Minute)); err != nil {
		t.Fatalf("unexpected error: %s", err)
	}
	if calls != 2 {
		t.Errorf("PUT called %d times, want 2", calls)
	}
	var got []string
	for _, request := range actions.list() {
		got = append(got, strings.Replace(request, vpsTestBase, "", 1))
	}
	if want := []string{`PUT  {"netbootMode":"rescue"}`, "POST /reboot"}; !slices.Equal(got, want) {
		t.Errorf("got requests %q, want %q", got, want)
	}
}
