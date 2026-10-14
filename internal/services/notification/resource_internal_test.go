package notification

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/mihari-inc/terraform-provider-mihari/internal/client"
)

func stateWithID(t *testing.T, id string) tfsdk.State {
	t.Helper()
	s := resourceSchema(t)
	state := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	m := channelModel{
		ID: types.StringValue(id), Name: types.StringValue("x"), Type: types.StringValue(TypeEmail),
		Enabled: types.BoolValue(true), Email: types.StringValue("a@example.com"),
		URL: types.StringNull(), SlackWebhookURL: types.StringNull(), CreatedAt: types.StringValue("2026-10-02T09:00:00.000Z"),
	}
	if diags := state.Set(context.Background(), &m); diags.HasError() {
		t.Fatalf("building state: %v", diags)
	}
	return state
}

func deleteWith(t *testing.T, c *client.Client) resource.DeleteResponse {
	t.Helper()
	r := &channelResource{client: c}
	resp := resource.DeleteResponse{State: stateWithID(t, "00000000-0000-4000-8000-000000000042")}
	r.Delete(context.Background(), resource.DeleteRequest{State: stateWithID(t, "00000000-0000-4000-8000-000000000042")}, &resp)
	return resp
}

// A channel already deleted elsewhere (between refresh and destroy) is not an error.
func TestDeleteTreatsNotFoundAsSuccess(t *testing.T) {
	c, seen := newRecordingClient(t, http.StatusNotFound, `{"statusCode":404,"message":"not found","error":"Not Found"}`)
	if resp := deleteWith(t, c); resp.Diagnostics.HasError() {
		t.Fatalf("diagnostics: %v", resp.Diagnostics)
	}
	if got := (*seen)[0]; got.method != http.MethodDelete || got.path != "/v1/notification-channels/00000000-0000-4000-8000-000000000042" {
		t.Fatalf("request = %+v", got)
	}
}

func TestDeleteSurfacesOtherErrors(t *testing.T) {
	c, _ := newRecordingClient(t, http.StatusForbidden, `{"statusCode":403,"message":"nope","error":"Forbidden"}`)
	resp := deleteWith(t, c)
	if !resp.Diagnostics.HasError() {
		t.Fatal("expected an error diagnostic")
	}
	if d := resp.Diagnostics.Errors()[0]; !strings.Contains(d.Summary(), "delete notification channel") {
		t.Fatalf("summary = %q", d.Summary())
	}
}
