package ovh

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/retry"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/ovh/go-ovh/ovh"
	"github.com/ovh/terraform-provider-ovh/v2/ovh/helpers"
	"github.com/ovh/terraform-provider-ovh/v2/ovh/ovhwrap"
	"github.com/ovh/terraform-provider-ovh/v2/ovh/types"
)

const (
	defaultOrderTimeout = 30 * time.Minute
)

var (
	reTerminateEmailToken = regexp.MustCompile(`.*/billing/confirmTerminate\?id=[[:alnum:]]+&token=([[:alnum:]]+).*`)
	terminateEmailMatch   = "/billing/confirmTerminate"
)

func genericOrderSchema(withOptions bool) map[string]*schema.Schema {
	var planOptionsMaxItems int
	if !withOptions {
		planOptionsMaxItems = 0
	}

	orderSchema := map[string]*schema.Schema{
		"ovh_subsidiary": {
			Type:     schema.TypeString,
			ForceNew: true,
			Optional: true,
			Computed: true,

			Description: "Ovh Subsidiary",
			ValidateFunc: func(v interface{}, k string) (ws []string, errors []error) {
				err := helpers.ValidateSubsidiary(v.(string))
				if err != nil {
					errors = append(errors, err)
				}
				return
			},
		},
		"payment_mean": {
			Type:        schema.TypeString,
			Optional:    true,
			ForceNew:    true,
			Deprecated:  "This field is not anymore used since the API has been deprecated in favor of /payment/mean. Now, the default payment mean is used.",
			Description: "Ovh payment mode",
			ValidateFunc: func(v interface{}, k string) (ws []string, errors []error) {
				err := helpers.ValidateStringEnum(strings.ToLower(v.(string)), []string{
					"default-payment-mean",
					"fidelity",
					"ovh-account",
				})
				if err != nil {
					errors = append(errors, err)
				}
				return
			},
		},

		"plan": {
			Type:     schema.TypeList,
			ForceNew: true,
			Optional: true,
			Computed: true,

			Description: "Product Plan to order",
			MaxItems:    1,
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					"duration": {
						Type:        schema.TypeString,
						Description: "Duration of the subscription, in ISO 8601 format (e.g. P1M, P1Y)",
						Required:    true,
					},
					"plan_code": {
						Type:        schema.TypeString,
						Description: "Plan code",
						Required:    true,
					},
					"pricing_mode": {
						Type:        schema.TypeString,
						Description: "Pricing mode (e.g. default), from the same price as the duration",
						Required:    true,
					},
					"catalog_name": {
						Type:        schema.TypeString,
						Description: "Catalog name",
						Optional:    true,
					},
					"configuration": {
						Type:        schema.TypeList,
						Optional:    true,
						ForceNew:    true,
						Description: "Representation of a configuration item for personalizing product",
						Elem: &schema.Resource{
							Schema: map[string]*schema.Schema{
								"label": {
									Type:        schema.TypeString,
									Description: "Identifier of the resource",
									Required:    true,
									ForceNew:    true,
								},
								"value": {
									Type:        schema.TypeString,
									Description: "Path to the resource in API.OVH.COM",
									Required:    true,
									ForceNew:    true,
								},
							},
						},
					},
				},
			},
		},

		"plan_option": {
			Type:        schema.TypeList,
			Optional:    true,
			ForceNew:    true,
			MaxItems:    planOptionsMaxItems,
			Description: "Product Plan to order",
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					"duration": {
						Type:        schema.TypeString,
						Description: "Duration of the subscription, in ISO 8601 format (e.g. P1M, P1Y)",
						Required:    true,
					},
					"plan_code": {
						Type:        schema.TypeString,
						Description: "Plan code",
						Required:    true,
					},
					"pricing_mode": {
						Type:        schema.TypeString,
						Description: "Pricing mode (e.g. default), from the same price as the duration",
						Required:    true,
					},
					"catalog_name": {
						Type:        schema.TypeString,
						Description: "Catalog name",
						Optional:    true,
					},
					"configuration": {
						Type:        schema.TypeList,
						Optional:    true,
						ForceNew:    true,
						Description: "Representation of a configuration item for personalizing product",
						Elem: &schema.Resource{
							Schema: map[string]*schema.Schema{
								"label": {
									Type:        schema.TypeString,
									Description: "Identifier of the resource",
									Required:    true,
									ForceNew:    true,
								},
								"value": {
									Type:        schema.TypeString,
									Description: "Path to the resource in API.OVH.COM",
									Required:    true,
									ForceNew:    true,
								},
							},
						},
					},
				},
			},
		},

		"order": {
			Type:        schema.TypeList,
			Computed:    true,
			Optional:    true,
			Description: "Details about an Order",
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					"date": {
						Type:        schema.TypeString,
						Description: "date",
						Computed:    true,
					},
					"order_id": {
						Type:        schema.TypeInt,
						Description: "order id",
						Computed:    true,
					},
					"expiration_date": {
						Type:        schema.TypeString,
						Description: "expiration date",
						Computed:    true,
					},
					"details": {
						Type:        schema.TypeList,
						Computed:    true,
						Description: "Information about a Bill entry",
						Elem: &schema.Resource{
							Schema: map[string]*schema.Schema{
								"description": {
									Type:        schema.TypeString,
									Description: "description",
									Computed:    true,
								},
								"order_detail_id": {
									Type:        schema.TypeInt,
									Description: "order detail id",
									Computed:    true,
								},
								"domain": {
									Type:        schema.TypeString,
									Description: "expiration date",
									Computed:    true,
								},
								"quantity": {
									Type:        schema.TypeString,
									Description: "quantity",
									Computed:    true,
								},
							},
						},
					},
				},
			},
		},
	}

	return orderSchema
}

func orderCreateFromResource(d *schema.ResourceData, meta interface{}, product string, waitForCompletion bool, timeout time.Duration) error {
	config := meta.(*Config)
	order := (&OrderModel{}).FromResource(d)

	err := orderCreate(order, config, product, waitForCompletion, timeout)
	if err != nil {
		return err
	}

	d.SetId(fmt.Sprint(order.Order.OrderId.ValueInt64()))

	return nil
}

func orderCreate(d *OrderModel, config *Config, product string, waitForCompletion bool, timeout time.Duration) error {
	if d.OvhSubsidiary.ValueString() == "" {
		subsidiary, err := getOVHSubsidiary(context.Background(), config.OVHClient)
		if err != nil {
			return fmt.Errorf("ovh_subsidiary is missing from configuration, and it couldn't be fetched automatically: %w", err)
		}
		d.OvhSubsidiary = types.NewTfStringValue(subsidiary)
	}
	if len(d.Plan.Elements()) == 0 {
		return fmt.Errorf("plan is missing from configuration")
	}

	// create Cart
	cartParams := &OrderCartCreateOpts{
		OvhSubsidiary: strings.ToUpper(d.OvhSubsidiary.ValueString()),
	}

	cart, err := orderCartCreate(config, cartParams, true)
	if err != nil {
		return fmt.Errorf("calling creating order cart: %q", err)
	}

	// Create Product Item
	item := &OrderCartItem{}
	cartPlanParamsList := d.Plan.Elements()
	cartPlanParams := cartPlanParamsList[0].(PlanValue)
	cartPlanParams.Quantity = types.TfInt64Value{Int64Value: basetypes.NewInt64Value(1)}

	log.Printf("[DEBUG] Will create order item %s for cart: %s", product, cart.CartId)
	endpoint := fmt.Sprintf("/order/cart/%s/%s", url.PathEscape(cart.CartId), product)
	if err := config.OVHClient.Post(endpoint, cartPlanParams, item); err != nil {
		return fmt.Errorf("calling Post %s with params %v:\n\t %q", endpoint, cartPlanParams, err)
	}

	// apply configurations
	configs := cartPlanParams.Configuration.Elements()

	for _, cfg := range configs {
		log.Printf("[DEBUG] Will create order cart item configuration for cart item: %s/%d",
			item.CartId,
			item.ItemId,
		)
		itemConfig := &OrderCartItemConfiguration{}
		endpoint := fmt.Sprintf("/order/cart/%s/item/%d/configuration",
			url.PathEscape(item.CartId),
			item.ItemId,
		)
		if err := config.OVHClient.Post(endpoint, cfg, itemConfig); err != nil {
			return fmt.Errorf("calling Post %s with params %v:\n\t %q", endpoint, cfg, err)
		}
	}

	planOptionValue := d.PlanOption.Elements()

	// Create Product Options Items
	for _, option := range planOptionValue {
		opt := option.(PlanOptionValue)

		log.Printf("[DEBUG] Will create order item options %s for cart: %s", product, cart.CartId)
		productOptionsItem := &OrderCartItem{}

		opt.ItemId = types.TfInt64Value{Int64Value: basetypes.NewInt64Value(item.ItemId)}
		opt.Quantity = types.TfInt64Value{Int64Value: basetypes.NewInt64Value(1)}

		endpoint := fmt.Sprintf("/order/cart/%s/%s/options", url.PathEscape(cart.CartId), product)
		if err := config.OVHClient.Post(endpoint, opt, productOptionsItem); err != nil {
			return fmt.Errorf("calling Post %s with params %v:\n\t %q", endpoint, cartPlanParams, err)
		}

		optionConfigs := opt.Configuration.Elements()
		for _, cfg := range optionConfigs {
			log.Printf("[DEBUG] Will create order cart item configuration for cart item: %s/%d",
				item.CartId,
				item.ItemId,
			)
			itemConfig := &OrderCartItemConfiguration{}
			endpoint := fmt.Sprintf("/order/cart/%s/item/%d/configuration",
				url.PathEscape(item.CartId),
				item.ItemId,
			)
			if err := config.OVHClient.Post(endpoint, cfg, itemConfig); err != nil {
				return fmt.Errorf("calling Post %s with params %v:\n\t %q", endpoint, cfg, err)
			}
		}
	}

	checkout, err := orderCartCheckoutAndPay(config, cart.CartId, product)
	if err != nil {
		return err
	}

	// Wait for order to be completed
	if waitForCompletion {
		if err := waitOrderCompletion(config, checkout.OrderID, timeout); err != nil {
			return fmt.Errorf("waiting for order (%d): %s", checkout.OrderID, err)
		}
	}

	d.Order.OrderId = types.TfInt64Value{Int64Value: basetypes.NewInt64Value(checkout.OrderID)}

	return nil
}

// orderCartCheckoutAndPay checks out the given cart and pays the resulting order
// with the default payment method, or with the fidelity account for a free order.
func orderCartCheckoutAndPay(config *Config, cartID, product string) (*OrderCartCheckout, error) {
	// get defaultPayment
	paymentIds := []int64{}
	endpoint := "/me/payment/method?default=true"
	if err := config.OVHClient.Get(endpoint, &paymentIds); err != nil {
		return nil, fmt.Errorf("calling Get %s \n\t %q", endpoint, err)
	}

	fallbackToFidelityAccount := false
	if len(paymentIds) == 0 {
		// check if amount of the order is 0€, we can try to use fidelity account to pay order
		log.Printf("[DEBUG] Will create order %s for cart: %s", product, cartID)
		checkout := &OrderCartCheckout{}

		endpoint = fmt.Sprintf("/order/cart/%s/checkout", url.PathEscape(cartID))
		if err := config.OVHClient.Get(endpoint, checkout); err != nil {
			return nil, fmt.Errorf("calling Get %s:\n\t %q", endpoint, err)
		}

		if checkout.Prices.WithoutTax.Value == 0 {
			fallbackToFidelityAccount = true

		} else {
			return nil, fmt.Errorf("no default payment found")
		}
	}

	// Create Order
	log.Printf("[DEBUG] Will create order %s for cart: %s", product, cartID)
	checkout := &OrderCartCheckout{}

	endpoint = fmt.Sprintf("/order/cart/%s/checkout", url.PathEscape(cartID))
	if err := config.OVHClient.Post(endpoint, nil, checkout); err != nil {
		return nil, fmt.Errorf("calling Post %s:\n\t %q", endpoint, err)
	}

	// Pay Order
	if !fallbackToFidelityAccount {
		log.Printf("[DEBUG] Will pay order %d with PaymentId %d", checkout.OrderID, paymentIds[0])

		endpoint = fmt.Sprintf(
			"/me/order/%d/pay",
			checkout.OrderID,
		)
		var paymentMethodOpts = &MeOrderPaymentMethodOpts{
			PaymentMethod: PaymentMethod{
				Id: paymentIds[0],
			},
		}
		if err := config.OVHClient.Post(endpoint, paymentMethodOpts, nil); err != nil {
			return nil, fmt.Errorf("calling Post %s:\n\t %q", endpoint, err)
		}
	} else {
		log.Printf("[DEBUG] Will pay free order %d with fidelityAccount", checkout.OrderID)
		endpoint = fmt.Sprintf(
			"/me/order/%d/payWithRegisteredPaymentMean",
			checkout.OrderID,
		)
		var paymentMethodOpts = &MeOrderPaymentOpts{
			PaymentMean: "fidelityAccount",
		}
		if err := config.OVHClient.Post(endpoint, paymentMethodOpts, nil); err != nil {
			return nil, fmt.Errorf("calling Post %s:\n\t %q", endpoint, err)
		}

	}

	return checkout, nil
}

func waitOrderCompletion(config *Config, orderID int64, timeout time.Duration) error {
	stateConf := &retry.StateChangeConf{
		Pending:    []string{"checking", "delivering", "ignoreerror"},
		Target:     []string{"delivered"},
		Refresh:    waitForOrder(config.OVHClient, orderID),
		Timeout:    timeout,
		Delay:      10 * time.Second,
		MinTimeout: 3 * time.Second,
	}

	_, err := stateConf.WaitForState()

	return err
}

func orderReadInResource(d *schema.ResourceData, meta interface{}) (*MeOrder, []*MeOrderDetail, error) {
	config := meta.(*Config)
	orderId := d.Id()

	order, details, err := orderRead(orderId, config)
	if err != nil {
		return nil, nil, err
	}

	detailsData := make([]map[string]interface{}, len(details))
	for i, detail := range details {
		detailsData[i] = detail.ToMap()
	}

	orderData := order.ToMap()
	orderData["details"] = detailsData
	d.Set("order", []interface{}{orderData})

	return order, details, nil
}

func orderRead(orderId string, config *Config) (*MeOrder, []*MeOrderDetail, error) {
	order := &MeOrder{}
	log.Printf("[DEBUG] Will read order %s", orderId)
	endpoint := fmt.Sprintf("/me/order/%s",
		url.PathEscape(orderId),
	)
	if err := config.OVHClient.Get(endpoint, &order); err != nil {
		return nil, nil, fmt.Errorf("calling get %s:\n\t %q", endpoint, err)
	}

	details, err := orderDetails(config.OVHClient, order.OrderId)
	if err != nil {
		return nil, nil, err
	}

	if len(details) < 1 {
		return nil, nil, fmt.Errorf("there is no order details for id %s. This shouldn't happen. This is a bug with the API", orderId)
	}

	return order, details, nil
}

type TerminateFunc func() (string, error)
type ConfirmTerminationFunc func(token string) error

// orderServiceOption orders an option on a delivered service and waits for the order completion:
// cart, POST /order/cartServiceOption/{product}/{serviceName}, option configuration, checkout and
// payment. The option delivery itself is product specific and left to the caller.
func orderServiceOption(ctx context.Context, config *Config, product, serviceName, ovhSubsidiary string, option PlanOptionValue) error {
	if ovhSubsidiary == "" {
		subsidiary, err := getOVHSubsidiary(ctx, config.OVHClient)
		if err != nil {
			return fmt.Errorf("ovh_subsidiary is missing from configuration, and it couldn't be fetched automatically: %w", err)
		}
		ovhSubsidiary = subsidiary
	}

	cart, err := orderCartCreate(config, &OrderCartCreateOpts{OvhSubsidiary: strings.ToUpper(ovhSubsidiary)}, true)
	if err != nil {
		return fmt.Errorf("creating order cart: %w", err)
	}

	params := &OrderCartServiceOptionCreateOpts{
		CartId:      cart.CartId,
		Duration:    option.Duration.ValueString(),
		PlanCode:    option.PlanCode.ValueString(),
		PricingMode: option.PricingMode.ValueString(),
		Quantity:    1,
	}
	item := &OrderCartItem{}
	log.Printf("[DEBUG] Will add option %s of %s %s to cart: %s", params.PlanCode, product, serviceName, cart.CartId)
	endpoint := fmt.Sprintf("/order/cartServiceOption/%s/%s", url.PathEscape(product), url.PathEscape(serviceName))
	if err := config.OVHClient.Post(endpoint, params, item); err != nil {
		return fmt.Errorf("calling Post %s with params %v: %w", endpoint, params, err)
	}

	for _, cfg := range option.Configuration.Elements() {
		endpoint := fmt.Sprintf("/order/cart/%s/item/%d/configuration", url.PathEscape(cart.CartId), item.ItemId)
		if err := config.OVHClient.Post(endpoint, cfg, &OrderCartItemConfiguration{}); err != nil {
			return fmt.Errorf("calling Post %s with params %v: %w", endpoint, cfg, err)
		}
	}

	checkout, err := orderCartCheckoutAndPay(config, cart.CartId, product+" option")
	if err != nil {
		return err
	}

	if err := waitOrderCompletion(config, checkout.OrderID, defaultOrderTimeout); err != nil {
		return fmt.Errorf("waiting for order (%d): %w", checkout.OrderID, err)
	}

	return nil
}

// orderTerminateServiceByResourceName terminates, through the generic /services routes, the service
// holding the given resource name: a product or one of its options (e.g. the BGP option of a
// vRack Services, named after its BGP identifier).
func orderTerminateServiceByResourceName(config *Config, resourceName string) error {
	serviceID, err := serviceIdFromResourceName(config.OVHClient, resourceName)
	if err != nil {
		return fmt.Errorf("failed to get service id to terminate service: %w", err)
	}

	terminate := func() (string, error) {
		log.Printf("[DEBUG] Will terminate service %s", resourceName)
		endpoint := fmt.Sprintf("/services/%d/terminate", serviceID)
		if err := config.OVHClient.Post(endpoint, nil, nil); err != nil {
			if errOvh, ok := err.(*ovh.APIError); ok && (errOvh.Code == 404 || errOvh.Code == 460) {
				return "", nil
			}
			return "", fmt.Errorf("calling Post %s:\n\t %q", endpoint, err)
		}
		return resourceName, nil
	}

	confirmTerminate := func(token string) error {
		log.Printf("[DEBUG] Will confirm termination of service %s", resourceName)
		endpoint := fmt.Sprintf("/services/%d/terminate/confirm", serviceID)
		if err := config.OVHClient.Post(endpoint, &ConfirmTerminationOpts{Token: token}, nil); err != nil {
			return fmt.Errorf("calling Post %s:\n\t %q", endpoint, err)
		}
		return nil
	}

	return orderDelete(config, terminate, confirmTerminate)
}

func orderDeleteFromResource(d *schema.ResourceData, meta interface{}, terminate TerminateFunc, confirm ConfirmTerminationFunc) error {
	config := meta.(*Config)

	if err := orderDelete(config, terminate, confirm); err != nil {
		return err
	}

	if d != nil {
		d.SetId("")
	}

	return nil
}

func orderDelete(config *Config, terminate TerminateFunc, confirm ConfirmTerminationFunc) error {
	return orderDeleteWithTimeout(context.Background(), config, 30*time.Minute, terminate, confirm)
}

// orderDeleteWithTimeout is orderDelete, waiting for the termination email at
// most timeout, or until ctx is done.
func orderDeleteWithTimeout(ctx context.Context, config *Config, timeout time.Duration, terminate TerminateFunc, confirm ConfirmTerminationFunc) error {
	oldEmailsIds, err := notificationEmailSortedIds(config)
	if err != nil {
		return err
	}

	match, err := terminate()
	if err != nil {
		return err
	}

	if match == "" {
		log.Printf("[INFO] nothing to terminate or service already suspended.")
		return nil
	}

	matches := []string{
		match,
		terminateEmailMatch,
	}

	var email *NotificationEmail
	// wait for email
	err = retry.RetryContext(ctx, timeout, func() *retry.RetryError {
		email, err = getNewNotificationEmail(matches, oldEmailsIds, config)
		if err != nil {
			log.Printf("[DEBUG] error while getting email notification. retry: %v", err)
			return retry.RetryableError(err)
		}

		if email == nil {
			return retry.RetryableError(fmt.Errorf("email notification not found"))
		}

		// Successful cascade delete
		log.Printf("[DEBUG] successfully found termination email for %s with id %d", match, email.Id)
		return nil
	})

	if err != nil {
		return fmt.Errorf("email notification not found: %v", err)
	}

	tokenMatch := reTerminateEmailToken.FindStringSubmatch(email.Body)
	if len(tokenMatch) != 2 {
		return fmt.Errorf("could not find termination token in email notification: %v", email.Id)
	}

	if err := confirm(tokenMatch[1]); err != nil {
		return err
	}

	return nil
}

func orderDetails(c *ovhwrap.Client, orderId int64) ([]*MeOrderDetail, error) {
	log.Printf("[DEBUG] Will read order details %d", orderId)
	detailIds := []int64{}
	endpoint := fmt.Sprintf("/me/order/%d/details", orderId)
	if err := c.Get(endpoint, &detailIds); err != nil {
		return nil, fmt.Errorf("calling get %s:\n\t %q", endpoint, err)
	}

	details := make([]*MeOrderDetail, len(detailIds))
	for i, detailId := range detailIds {
		detail := &MeOrderDetail{}
		log.Printf("[DEBUG] Will read order detail %d/%d", orderId, detailId)
		endpoint := fmt.Sprintf("/me/order/%d/details/%d", orderId, detailId)
		if err := c.Get(endpoint, detail); err != nil {
			return nil, fmt.Errorf("calling get %s:\n\t %q", endpoint, err)
		}

		detailExtension := &MeOrderDetailExtension{}
		log.Printf("[DEBUG] Will read order detail extension %d/%d", orderId, detailId)
		endpoint = fmt.Sprintf("/me/order/%d/details/%d/extension", orderId, detailId)
		if err := c.Get(endpoint, detailExtension); err != nil {
			return nil, fmt.Errorf("calling get %s:\n\t %q", endpoint, err)
		}
		detail.Extension = detailExtension

		details[i] = detail
	}
	return details, nil
}

func serviceNameFromOrder(c *ovhwrap.Client, orderId int64, plan string) (string, error) {
	detailIds := []int64{}
	endpoint := fmt.Sprintf("/me/order/%d/details", orderId)
	if err := c.Get(endpoint, &detailIds); err != nil {
		return "", fmt.Errorf("calling get %s:\n\t %q", endpoint, err)
	}

	switch c.Endpoint() {
	case ovh.Endpoints["ovh-us"]:
		return serviceNameFromOrderDetailsOperations(c, orderId, detailIds)
	default:
		return serviceNameFromOrderDetailsExtension(c, plan, orderId, detailIds)
	}
}

// serviceNameFromOrderDetailsOperations retrieves the service name from an order ID using
// the route `/me/order/{orderId}/details/{detailId}/operations`.
// It is used in the US where route `/me/order/{orderId}/details/{detailId}/extension` does not exist.
func serviceNameFromOrderDetailsOperations(c *ovhwrap.Client, orderId int64, detailIds []int64) (string, error) {
	for _, detailId := range detailIds {
		operations, err := orderDetailOperations(c, orderId, detailId)
		if err != nil {
			return "", fmt.Errorf("could not read order details operations: %q", err)
		}
		for _, operation := range operations {
			return operation.Resource.Name, nil
		}
	}

	return "", errors.New("serviceName not found")
}

// serviceNameFromOrderDetailsExtension retrieves the service name from an order ID using
// the route `/me/order/{orderId}/details/{detailId}/extension`.
// It is used everywhere except in the US region.
func serviceNameFromOrderDetailsExtension(c *ovhwrap.Client, plan string, orderId int64, detailIds []int64) (string, error) {
	for _, detailId := range detailIds {
		detailExtension := &MeOrderDetailExtension{}
		log.Printf("[DEBUG] Will read order detail extension %d/%d", orderId, detailId)
		endpoint := fmt.Sprintf("/me/order/%d/details/%d/extension", orderId, detailId)
		if err := c.Get(endpoint, detailExtension); err != nil {
			return "", fmt.Errorf("calling get %s:\n\t %q", endpoint, err)
		}

		if detailExtension.Order.Plan.Code != plan {
			continue
		}

		detail := &MeOrderDetail{}
		log.Printf("[DEBUG] Will read order detail %d/%d", orderId, detailId)
		endpoint = fmt.Sprintf("/me/order/%d/details/%d", orderId, detailId)
		if err := c.Get(endpoint, detail); err != nil {
			return "", fmt.Errorf("calling get %s:\n\t %q", endpoint, err)
		}

		return detail.Domain, nil
	}

	return "", errors.New("serviceName not found")
}

func waitForOrder(c *ovhwrap.Client, id int64) retry.StateRefreshFunc {
	return func() (interface{}, string, error) {
		var r string
		endpoint := fmt.Sprintf("/me/order/%d/status", id)
		if err := c.Get(endpoint, &r); err != nil {
			if errOvh, ok := err.(*ovh.APIError); ok && errOvh.Code == 404 {
				log.Printf("[DEBUG] order id %d deleted", id)
				return nil, "deleted", nil
			}

			log.Printf("[WARNING] order id %d ignore error: %v", id, err)
			return nil, "ignoreerror", nil
		}

		log.Printf("[DEBUG] Pending order: %s", r)
		return r, r, nil
	}
}

func waitOrderCompletionV2(ctx context.Context, config *Config, orderID int64) (string, error) {
	endpoint := fmt.Sprintf("/me/order/%d/status", orderID)

	stateConf := &retry.StateChangeConf{
		Pending: []string{"checking", "delivering"},
		Target:  []string{"delivered"},
		Refresh: func() (interface{}, string, error) {
			var status string
			if err := config.OVHClient.Get(endpoint, &status); err != nil {
				if errOvh, ok := err.(*ovh.APIError); ok && errOvh.Code == 404 {
					log.Printf("[DEBUG] order id %d deleted", orderID)
					return nil, "deleted", nil
				}

				log.Printf("[WARNING] order id %d, got error: %v", orderID, err)
				return nil, "error", err
			}

			return status, status, nil
		},
		Timeout:    2 * time.Hour,
		Delay:      1 * time.Minute,
		MinTimeout: 30 * time.Second,
	}

	result, err := stateConf.WaitForStateContext(ctx)
	if err != nil {
		return "error", err
	}

	return result.(string), err
}

func orderDetailOperations(c *ovhwrap.Client, orderId int64, orderDetailId int64) ([]*MeOrderDetailOperation, error) {
	log.Printf("[DEBUG] Will list order detail operations %d/%d", orderId, orderDetailId)
	operationsIds := []int64{}
	endpoint := fmt.Sprintf("/me/order/%d/details/%d/operations", orderId, orderDetailId)
	if err := c.Get(endpoint, &operationsIds); err != nil {
		return nil, fmt.Errorf("calling get %s:\n\t %q", endpoint, err)
	}

	operations := make([]*MeOrderDetailOperation, len(operationsIds))
	for i, operationId := range operationsIds {
		operation := &MeOrderDetailOperation{}
		log.Printf("[DEBUG] Will read order detail operations %d/%d/%d", orderId, orderDetailId, operationId)
		endpoint := fmt.Sprintf("/me/order/%d/details/%d/operations/%d", orderId, orderDetailId, operationId)
		if err := c.Get(endpoint, operation); err != nil {
			return nil, fmt.Errorf("calling get %s:\n\t %q", endpoint, err)
		}

		operations[i] = operation
	}
	return operations, nil
}

func getOVHSubsidiary(ctx context.Context, c *ovhwrap.Client) (string, error) {
	var response MeResponse

	if err := c.GetWithContext(ctx, "/me", &response); err != nil {
		return "", err
	}

	return response.OvhSubsidiary, nil
}
