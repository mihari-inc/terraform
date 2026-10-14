package escalation

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// stateWithID builds the state of a policy known only by its ID.
func stateWithID(t *testing.T, r *policyResource) tfsdk.State {
	t.Helper()
	ctx := context.Background()
	var sr resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &sr)
	if sr.Diagnostics.HasError() {
		t.Fatalf("schema: %v", sr.Diagnostics)
	}
	st := tfsdk.State{Schema: sr.Schema, Raw: tftypes.NewValue(sr.Schema.Type().TerraformType(ctx), nil)}
	diags := st.Set(ctx, &policyModel{
		ID:          types.StringValue(testPolicyID),
		Name:        types.StringValue("Payments"),
		Description: types.StringNull(),
		Steps:       types.ListNull(stepObjectType),
		CreatedAt:   types.StringValue("2026-10-02T09:00:00.000Z"),
	})
	if diags.HasError() {
		t.Fatalf("state: %v", diags)
	}
	return st
}

const serverError = `{"statusCode":500,"message":"Internal server error"}`

func TestRead_notFoundRemovesResource(t *testing.T) {
	c, rec := serve(t, http.StatusNotFound, `{"statusCode":404,"message":"Escalation policy x not found","error":"Not Found"}`)
	r := &policyResource{client: c}
	st := stateWithID(t, r)
	resp := resource.ReadResponse{State: st}
	r.Read(context.Background(), resource.ReadRequest{State: st}, &resp)

	if resp.Diagnostics.HasError() {
		t.Fatalf("diagnostics: %v", resp.Diagnostics)
	}
	if !resp.State.Raw.IsNull() {
		t.Fatal("a policy deleted outside Terraform must be removed from the state")
	}
	if rec.method != http.MethodGet || rec.path != "/v1/escalation-policies/"+testPolicyID {
		t.Fatalf("request = %s %s", rec.method, rec.path)
	}
}

func TestRead_serverErrorIsReported(t *testing.T) {
	c, _ := serve(t, http.StatusInternalServerError, serverError)
	r := &policyResource{client: c}
	st := stateWithID(t, r)
	resp := resource.ReadResponse{State: st}
	r.Read(context.Background(), resource.ReadRequest{State: st}, &resp)

	if !resp.Diagnostics.HasError() || resp.State.Raw.IsNull() {
		t.Fatalf("a failed read must error and keep the state: %v", resp.Diagnostics)
	}
	if got := resp.Diagnostics.Errors()[0].Summary(); got != "Unable to read escalation policy" {
		t.Fatalf("summary = %q", got)
	}
}

func TestRead_refreshesFromAPI(t *testing.T) {
	c, _ := serve(t, http.StatusOK, policyResponse)
	r := &policyResource{client: c}
	st := stateWithID(t, r)
	resp := resource.ReadResponse{State: st}
	r.Read(context.Background(), resource.ReadRequest{State: st}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("diagnostics: %v", resp.Diagnostics)
	}

	var got policyModel
	if diags := resp.State.Get(context.Background(), &got); diags.HasError() {
		t.Fatalf("state: %v", diags)
	}
	// Steps added outside Terraform show up even though the state had none,
	// in position order whatever the order of the answer.
	if len(got.Steps.Elements()) != 2 {
		t.Fatalf("steps = %v", got.Steps)
	}
	first := got.Steps.Elements()[0].(types.Object).Attributes()
	if first["delay_minutes"].(types.Int64).ValueInt64() != 0 {
		t.Fatalf("first step = %v", first)
	}
}

func TestDelete_notFoundIsSuccess(t *testing.T) {
	c, rec := serve(t, http.StatusNotFound, `{"statusCode":404,"message":"Escalation policy x not found","error":"Not Found"}`)
	r := &policyResource{client: c}
	st := stateWithID(t, r)
	resp := resource.DeleteResponse{State: st}
	r.Delete(context.Background(), resource.DeleteRequest{State: st}, &resp)

	if resp.Diagnostics.HasError() {
		t.Fatalf("deleting an already deleted policy must succeed: %v", resp.Diagnostics)
	}
	if rec.method != http.MethodDelete {
		t.Fatalf("method = %s", rec.method)
	}
}

func TestDelete_errorIsReported(t *testing.T) {
	c, _ := serve(t, http.StatusConflict, `{"statusCode":409,"message":"Escalation policy is in use","error":"Conflict"}`)
	r := &policyResource{client: c}
	st := stateWithID(t, r)
	resp := resource.DeleteResponse{State: st}
	r.Delete(context.Background(), resource.DeleteRequest{State: st}, &resp)

	if !resp.Diagnostics.HasError() {
		t.Fatal("a refused delete must be an error")
	}
	if detail := resp.Diagnostics.Errors()[0].Detail(); !strings.Contains(detail, "Escalation policy is in use") {
		t.Fatalf("detail = %q", detail)
	}
}
