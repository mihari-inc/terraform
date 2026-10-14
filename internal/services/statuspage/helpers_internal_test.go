package statuspage

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestDecidePassword(t *testing.T) {
	null := types.Int64Null()
	v1, v2 := types.Int64Value(1), types.Int64Value(2)
	yes, no := types.BoolValue(true), types.BoolValue(false)
	cases := []struct {
		name           string
		prior, planned types.Int64
		priorProtected types.Bool
		want           passwordAction
	}{
		{"not managed, unprotected", null, null, no, passwordKeep},
		{"not managed, protected in the UI", null, null, yes, passwordKeep},
		{"first set", null, v1, no, passwordSet},
		{"first set over a UI password", null, v1, yes, passwordSet},
		{"rotation", v1, v2, yes, passwordSet},
		{"unchanged", v1, v1, yes, passwordKeep},
		{"removed outside Terraform", v1, v1, no, passwordSet},
		{"unknown version", v1, types.Int64Unknown(), yes, passwordSet},
		{"removed from configuration", v1, null, yes, passwordClear},
		{"removed after a UI clear", v1, null, no, passwordClear},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := decidePassword(tc.prior, tc.planned, tc.priorProtected); got != tc.want {
				t.Fatalf("decidePassword = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestCanonicalIP(t *testing.T) {
	cases := map[string]string{
		"203.0.113.7":          "203.0.113.7",
		"10.0.0.1/8":           "10.0.0.0/8",
		"2001:DB8::1":          "2001:db8::1",
		"2001:db8:0:0::/32":    "2001:db8::/32",
		"0000:0000::1":         "::1",
		"192.168.1.0/24":       "192.168.1.0/24",
		"::ffff:192.0.2.1":     "::ffff:192.0.2.1",
		"2001:db8::abcd/128":   "2001:db8::abcd/128",
		"10.0.0.0/32":          "10.0.0.0/32",
		"fe80::1/64":           "fe80::/64",
		"172.16.5.4/12":        "172.16.0.0/12",
		"2001:0db8::0001/64":   "2001:db8::/64",
		"198.51.100.255/32":    "198.51.100.255/32",
		"100.64.0.0/10":        "100.64.0.0/10",
		"2001:db8:1:2:3:4:5:6": "2001:db8:1:2:3:4:5:6",
	}
	for in, want := range cases {
		got, ok := canonicalIP(in)
		if !ok || got != want {
			t.Errorf("canonicalIP(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
	for _, bad := range []string{"", "not-an-ip", "10.0.0.0/33", " 10.0.0.1", "10.0.0.1 ", "10.0.0", "example.com", "fe80::1%eth0", "010.0.0.1"} {
		if _, ok := canonicalIP(bad); ok {
			t.Errorf("canonicalIP(%q) accepted", bad)
		}
	}
}

func TestPreferSpelling(t *testing.T) {
	known := []string{"10.0.0.1/8", "2001:DB8::1", "192.0.2.4"}
	api := []string{"10.0.0.0/8", "2001:db8::1", "198.51.100.0/24"}
	got := preferSpelling(known, api)
	want := []string{"10.0.0.1/8", "2001:DB8::1", "198.51.100.0/24"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("preferSpelling = %v, want %v", got, want)
	}
	if got := preferSpelling(nil, []string{}); len(got) != 0 || got == nil {
		t.Fatalf("preferSpelling(nil, []) = %#v, want an empty non-nil slice", got)
	}

	// A spelling the API echoed verbatim is never replaced by another
	// configured spelling of the same block.
	known = []string{"10.0.0.0/8", "10.0.0.1/8"}
	if got := preferSpelling(known, []string{"10.0.0.0/8", "10.0.0.1/8"}); !reflect.DeepEqual(got, known) {
		t.Fatalf("verbatim values replaced: %v", got)
	}
	if got := preferSpelling(known, []string{"10.0.0.0/8"}); !reflect.DeepEqual(got, []string{"10.0.0.0/8"}) {
		t.Fatalf("server-side dedup = %v, want [10.0.0.0/8]", got)
	}
	// Never produces duplicates (a set cannot hold them).
	if got := preferSpelling([]string{"2001:DB8::1"}, []string{"2001:db8::1", "2001:0db8::1"}); len(got) != 2 || got[0] == got[1] {
		t.Fatalf("duplicates produced: %v", got)
	}
}

func TestTrimmedValidator(t *testing.T) {
	ctx := context.Background()
	cases := map[string]bool{
		"API":            true,
		"Core services":  true,
		" API":           false,
		"API\n":          false,
		"API\u00a0":      false, // no-break space: JavaScript trim() removes it
		"\ufeffAPI":      false,
		"Line\nbreak ok": true,
	}
	for value, ok := range cases {
		var resp validator.StringResponse
		trimmedValidator{}.ValidateString(ctx, validator.StringRequest{ConfigValue: types.StringValue(value)}, &resp)
		if resp.Diagnostics.HasError() == ok {
			t.Errorf("%q: error = %v, want valid = %v", value, resp.Diagnostics.HasError(), ok)
		}
	}
	var resp validator.StringResponse
	trimmedValidator{}.ValidateString(ctx, validator.StringRequest{ConfigValue: types.StringUnknown()}, &resp)
	if resp.Diagnostics.HasError() {
		t.Error("an unknown value must not be rejected")
	}
}

func TestIDValue_keepsConfiguredCase(t *testing.T) {
	upper := types.StringValue("AAAAAAAA-0000-4000-8000-000000000001")
	if got := idValue(upper, "aaaaaaaa-0000-4000-8000-000000000001"); !got.Equal(upper) {
		t.Fatalf("idValue = %v, want the configured spelling", got)
	}
	if got := idValue(upper, "bbbbbbbb-0000-4000-8000-000000000001"); got.ValueString() != "bbbbbbbb-0000-4000-8000-000000000001" {
		t.Fatalf("idValue = %v, want the API value", got)
	}
	if got := nullableIDValue(upper, nil); !got.IsNull() {
		t.Fatalf("nullableIDValue(nil) = %v, want null", got)
	}
	empty := ""
	if got := nullableIDValue(types.StringNull(), &empty); !got.IsNull() {
		t.Fatalf("nullableIDValue(\"\") = %v, want null", got)
	}
}

func TestStatusPageUpgradeState_refusesV1State(t *testing.T) {
	r := &statusPageResource{}
	upgraders := r.UpgradeState(context.Background())
	up, ok := upgraders[0]
	if !ok || len(upgraders) != 1 {
		t.Fatalf("expected exactly one upgrader from version 0, got %v", upgraders)
	}
	var resp resource.UpgradeStateResponse
	up.StateUpgrader(context.Background(), resource.UpgradeStateRequest{}, &resp)
	if !resp.Diagnostics.HasError() {
		t.Fatal("upgrading v1 state must fail")
	}
	if detail := resp.Diagnostics.Errors()[0].Detail(); !strings.Contains(detail, "mihari_status_page") {
		t.Fatalf("diagnostic does not name the type: %s", detail)
	}

	var schemaResp resource.SchemaResponse
	r.Schema(context.Background(), resource.SchemaRequest{}, &schemaResp)
	if schemaResp.Schema.Version != 1 {
		t.Fatalf("schema version = %d, want 1", schemaResp.Schema.Version)
	}
}

// Every attribute of every data source documents itself.
func TestDataSourceSchemasAreDocumented(t *testing.T) {
	ctx := context.Background()
	for _, f := range DataSources() {
		ds := f()
		var meta datasource.MetadataResponse
		ds.Metadata(ctx, datasource.MetadataRequest{ProviderTypeName: "mihari"}, &meta)
		var resp datasource.SchemaResponse
		ds.Schema(ctx, datasource.SchemaRequest{}, &resp)
		if resp.Diagnostics.HasError() {
			t.Fatalf("%s: %v", meta.TypeName, resp.Diagnostics)
		}
		if resp.Schema.MarkdownDescription == "" {
			t.Errorf("%s has no MarkdownDescription", meta.TypeName)
		}
		for name, a := range resp.Schema.Attributes {
			if a.GetMarkdownDescription() == "" {
				t.Errorf("%s.%s has no MarkdownDescription", meta.TypeName, name)
			}
			if nested, ok := a.(dsschema.SingleNestedAttribute); ok {
				for child, c := range nested.Attributes {
					if c.GetMarkdownDescription() == "" {
						t.Errorf("%s.%s.%s has no MarkdownDescription", meta.TypeName, name, child)
					}
				}
			}
		}
		if diags := resp.Schema.ValidateImplementation(ctx); diags.HasError() {
			t.Errorf("%s: invalid schema: %v", meta.TypeName, diags)
		}
	}
}

// Every attribute of every schema documents itself (the registry docs).
func TestSchemasAreDocumented(t *testing.T) {
	ctx := context.Background()
	for _, f := range Resources() {
		var meta resource.MetadataResponse
		res := f()
		res.Metadata(ctx, resource.MetadataRequest{ProviderTypeName: "mihari"}, &meta)
		var resp resource.SchemaResponse
		res.Schema(ctx, resource.SchemaRequest{}, &resp)
		if resp.Diagnostics.HasError() {
			t.Fatalf("%s: %v", meta.TypeName, resp.Diagnostics)
		}
		if resp.Schema.MarkdownDescription == "" {
			t.Errorf("%s has no MarkdownDescription", meta.TypeName)
		}
		for name, attr := range resp.Schema.Attributes {
			if attr.GetMarkdownDescription() == "" {
				t.Errorf("%s.%s has no MarkdownDescription", meta.TypeName, name)
			}
			if nested, ok := attr.(schema.SingleNestedAttribute); ok {
				for child, c := range nested.Attributes {
					if c.GetMarkdownDescription() == "" {
						t.Errorf("%s.%s.%s has no MarkdownDescription", meta.TypeName, name, child)
					}
				}
			}
		}
		if diags := resp.Schema.ValidateImplementation(ctx); diags.HasError() {
			t.Errorf("%s: invalid schema: %v", meta.TypeName, diags)
		}
	}
}
