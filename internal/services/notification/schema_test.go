package notification

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func resourceSchema(t *testing.T) rschema.Schema {
	t.Helper()
	ctx := context.Background()
	var resp resource.SchemaResponse
	NewNotificationChannelResource().Schema(ctx, resource.SchemaRequest{}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("schema: %v", resp.Diagnostics)
	}
	if diags := resp.Schema.ValidateImplementation(ctx); diags.HasError() {
		t.Fatalf("schema implementation: %v", diags)
	}
	return resp.Schema
}

func dataSourceSchema(t *testing.T) dschema.Schema {
	t.Helper()
	ctx := context.Background()
	var resp datasource.SchemaResponse
	NewNotificationChannelDataSource().Schema(ctx, datasource.SchemaRequest{}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("schema: %v", resp.Diagnostics)
	}
	if diags := resp.Schema.ValidateImplementation(ctx); diags.HasError() {
		t.Fatalf("schema implementation: %v", diags)
	}
	return resp.Schema
}

func TestResourceSchema(t *testing.T) {
	s := resourceSchema(t)
	if strings.TrimSpace(s.MarkdownDescription) == "" {
		t.Error("resource has no MarkdownDescription")
	}
	want := []string{"id", "name", "type", "enabled", "email", "url", "slack_webhook_url", "created_at"}
	if len(s.Attributes) != len(want) {
		t.Errorf("attributes = %d, want %d", len(s.Attributes), len(want))
	}
	for _, name := range want {
		a, ok := s.Attributes[name]
		if !ok {
			t.Errorf("attribute %s missing", name)
			continue
		}
		if strings.TrimSpace(a.GetMarkdownDescription()) == "" {
			t.Errorf("%s has no MarkdownDescription", name)
		}
		wantSensitive := name == "url" || name == "slack_webhook_url"
		if a.IsSensitive() != wantSensitive {
			t.Errorf("%s sensitive = %v, want %v", name, a.IsSensitive(), wantSensitive)
		}
	}

	typeAttr, ok := s.Attributes["type"].(rschema.StringAttribute)
	if !ok || !typeAttr.Required || len(typeAttr.PlanModifiers) != 1 {
		t.Errorf("type must be Required with RequiresReplace: %+v", s.Attributes["type"])
	}
	for _, name := range []string{"name", "email", "url", "slack_webhook_url"} {
		if a, ok := s.Attributes[name].(rschema.StringAttribute); !ok || len(a.PlanModifiers) != 0 {
			t.Errorf("%s must update in place (no plan modifier)", name)
		}
	}
	enabled, ok := s.Attributes["enabled"].(rschema.BoolAttribute)
	if !ok || !enabled.Optional || !enabled.Computed || enabled.Default == nil {
		t.Errorf("enabled must be Optional+Computed with a default: %+v", s.Attributes["enabled"])
	}
}

func TestDataSourceSchema(t *testing.T) {
	s := dataSourceSchema(t)
	if strings.TrimSpace(s.MarkdownDescription) == "" {
		t.Error("data source has no MarkdownDescription")
	}
	for name, a := range s.Attributes {
		if strings.TrimSpace(a.GetMarkdownDescription()) == "" {
			t.Errorf("%s has no MarkdownDescription", name)
		}
		wantSensitive := name == "url" || name == "slack_webhook_url"
		if a.IsSensitive() != wantSensitive {
			t.Errorf("%s sensitive = %v, want %v", name, a.IsSensitive(), wantSensitive)
		}
	}
	for _, name := range []string{"id", "name"} {
		if a := s.Attributes[name]; !a.IsOptional() || !a.IsComputed() {
			t.Errorf("%s must be Optional+Computed", name)
		}
	}
}

func TestHTTPSURLValidatorDoesNotEchoTheSecret(t *testing.T) {
	secret := "http://hooks.example.com/T/B/very-secret-token"
	req := validator.StringRequest{Path: path.Root("url"), ConfigValue: types.StringValue(secret)}
	var resp validator.StringResponse
	httpsURLValidator{}.ValidateString(context.Background(), req, &resp)
	if !resp.Diagnostics.HasError() {
		t.Fatal("expected an error for an http URL")
	}
	for _, d := range resp.Diagnostics {
		if strings.Contains(d.Detail(), "very-secret-token") || strings.Contains(d.Summary(), "very-secret-token") {
			t.Fatalf("diagnostic leaks the URL: %s / %s", d.Summary(), d.Detail())
		}
	}

	for _, v := range []types.String{types.StringNull(), types.StringUnknown()} {
		var resp validator.StringResponse
		httpsURLValidator{}.ValidateString(context.Background(), validator.StringRequest{Path: path.Root("url"), ConfigValue: v}, &resp)
		if resp.Diagnostics.HasError() {
			t.Fatalf("null/unknown must not be validated: %v", resp.Diagnostics)
		}
	}
}
