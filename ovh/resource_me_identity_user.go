package ovh

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strconv"
	"strings"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/ovh/terraform-provider-ovh/v2/ovh/helpers"
)

func resourceMeIdentityUser() *schema.Resource {
	return &schema.Resource{
		Create: resourceMeIdentityUserCreate,
		Read:   resourceMeIdentityUserRead,
		Update: resourceMeIdentityUserUpdate,
		Delete: resourceMeIdentityUserDelete,

		Importer: &schema.ResourceImporter{
			State: func(d *schema.ResourceData, meta interface{}) ([]*schema.ResourceData, error) {
				return []*schema.ResourceData{d}, nil
			},
		},

		Schema: map[string]*schema.Schema{
			"description": {
				Type:        schema.TypeString,
				Optional:    true,
				Description: "User description",
			},
			"urn": {
				Type:     schema.TypeString,
				Computed: true,
			},
			"email": {
				Type:        schema.TypeString,
				Required:    true,
				Description: "User's email",
			},
			"group": {
				Type:        schema.TypeString,
				Optional:    true,
				Default:     "DEFAULT",
				Description: "User's group",
			},
			"login": {
				Type:        schema.TypeString,
				Required:    true,
				ForceNew:    true,
				Description: "User's login suffix",
			},
			"password": {
				Type:         schema.TypeString,
				Optional:     true,
				Sensitive:    true,
				ExactlyOneOf: []string{"password", "password_wo"},
				Description:  "Initial password, stored in the state",
			},
			"password_wo": {
				Type:         schema.TypeString,
				Optional:     true,
				Sensitive:    true,
				WriteOnly:    true,
				ExactlyOneOf: []string{"password", "password_wo"},
				Description:  "Write-only initial password, used only when creating the user",
			},
			"creation": {
				Type:        schema.TypeString,
				Computed:    true,
				Description: "Creation date of this user",
			},
			"last_update": {
				Type:        schema.TypeString,
				Computed:    true,
				Description: "Last update of this user",
			},
			"password_last_update": {
				Type:        schema.TypeString,
				Computed:    true,
				Description: "When the user changed his password for the last time",
			},
			"status": {
				Type:        schema.TypeString,
				Computed:    true,
				Description: "Current user's status",
			},
		},
	}
}

// Common function with the datasource
func resourceMeIdentityUserRead(d *schema.ResourceData, meta interface{}) error {
	config := meta.(*Config)

	identityUser := &MeIdentityUserResponse{}

	endpoint := fmt.Sprintf("/me/identity/user/%s", d.Id())
	if err := config.OVHClient.Get(endpoint, identityUser); err != nil {
		return helpers.CheckDeleted(d, err, endpoint)
	}

	d.Set("urn", fmt.Sprintf("urn:v1:%s:identity:user:%s/%s", config.Plate, config.Account, identityUser.Login))

	d.Set("login", identityUser.Login)
	d.Set("creation", identityUser.Creation)
	d.Set("description", identityUser.Description)
	d.Set("email", identityUser.Email)
	d.Set("group", identityUser.Group)
	d.Set("last_update", identityUser.LastUpdate)
	d.Set("password_last_update", identityUser.PasswordLastUpdate)
	d.Set("status", identityUser.Status)

	return nil
}

func resourceMeIdentityUserCreate(d *schema.ResourceData, meta interface{}) error {
	config := meta.(*Config)

	description := d.Get("description").(string)
	email := d.Get("email").(string)
	group := d.Get("group").(string)
	login := d.Get("login").(string)
	password := d.Get("password").(string)

	// The SDK only exposes write-only arguments in the raw configuration.
	passwordWO, diags := d.GetRawConfigAt(cty.GetAttrPath("password_wo"))
	if diags.HasError() {
		return fmt.Errorf("reading password_wo: %s: %s", diags[0].Summary, diags[0].Detail)
	}
	if !passwordWO.IsKnown() {
		return fmt.Errorf("password_wo must be known when creating the user")
	}
	if !passwordWO.IsNull() {
		password = passwordWO.AsString()
	}

	params := &MeIdentityUserCreateOpts{
		Description: description,
		Email:       email,
		Group:       group,
		Login:       login,
		Password:    password,
	}

	log.Printf("[DEBUG] Will create identity user: %s", params.Email)

	ctx := context.WithValue(context.Background(), skipHTTPLogging{}, true)
	err := config.OVHClient.PostWithContext(ctx, "/me/identity/user", params, nil)
	if err != nil {
		detail := redactIdentityUserPassword(err.Error(), password)
		return fmt.Errorf("Error creating identity user %s:\n\t %q", params.Email, detail)
	}

	d.SetId(login)

	return resourceMeIdentityUserRead(d, meta)
}

func resourceMeIdentityUserUpdate(d *schema.ResourceData, meta interface{}) error {
	// Switching to password_wo only removes the previous password from state.
	raw := d.GetRawConfig()
	usesWriteOnlyPassword := !raw.IsNull() && !raw.GetAttr("password_wo").IsNull()
	if usesWriteOnlyPassword && !d.HasChanges("description", "email", "group") {
		return resourceMeIdentityUserRead(d, meta)
	}

	config := meta.(*Config)

	id := d.Id()
	description := d.Get("description").(string)
	email := d.Get("email").(string)
	group := d.Get("group").(string)
	params := &MeIdentityUserUpdateOpts{
		Description: description,
		Email:       email,
		Group:       group,
	}
	err := config.OVHClient.Put(
		fmt.Sprintf("/me/identity/user/%s", id),
		params,
		nil,
	)
	if err != nil {
		return fmt.Errorf("Unable to update identity user %s:\n\t %q", id, err)
	}

	log.Printf("[DEBUG] Updated identity user %s", id)
	return resourceMeIdentityUserRead(d, meta)
}

func resourceMeIdentityUserDelete(d *schema.ResourceData, meta interface{}) error {
	config := meta.(*Config)

	id := d.Id()
	err := config.OVHClient.Delete(
		fmt.Sprintf("/me/identity/user/%s", id),
		nil,
	)
	if err != nil {
		return fmt.Errorf("Unable to delete identity user %s:\n\t %q", id, err)
	}

	log.Printf("[DEBUG] Deleted identity user %s", id)
	d.SetId("")
	return nil
}

// go-ovh quotes API messages, which can themselves contain a JSON request body.
func redactIdentityUserPassword(detail, password string) string {
	if password == "" {
		return detail
	}
	quoted := func(value string) string {
		q := strconv.Quote(value)
		return q[1 : len(q)-1]
	}
	encoded, _ := json.Marshal(password) // A string always marshals successfully.
	jsonValue := string(encoded[1 : len(encoded)-1])
	const mask = "[REDACTED]"
	return strings.NewReplacer(
		quoted(jsonValue), mask, quoted(quoted(password)), mask,
		jsonValue, mask, quoted(password), mask, password, mask,
	).Replace(detail)
}
