package provider

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	fwprovider "github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/resource"
)

// The registry docs and the upgrade guide promise exactly these type names.
func TestProviderRegistersEveryType(t *testing.T) {
	ctx := context.Background()
	p := New("test", "none")()

	var meta fwprovider.MetadataResponse
	p.Metadata(ctx, fwprovider.MetadataRequest{}, &meta)
	if meta.TypeName != "mihari" {
		t.Fatalf("type name = %q", meta.TypeName)
	}

	seen := map[string]bool{}
	for _, f := range p.Resources(ctx) {
		var resp resource.MetadataResponse
		f().Metadata(ctx, resource.MetadataRequest{ProviderTypeName: "mihari"}, &resp)
		if seen["resource."+resp.TypeName] {
			t.Fatalf("duplicate resource %s", resp.TypeName)
		}
		seen["resource."+resp.TypeName] = true
	}
	for _, f := range p.DataSources(ctx) {
		var resp datasource.MetadataResponse
		f().Metadata(ctx, datasource.MetadataRequest{ProviderTypeName: "mihari"}, &resp)
		if seen["data."+resp.TypeName] {
			t.Fatalf("duplicate data source %s", resp.TypeName)
		}
		seen["data."+resp.TypeName] = true
	}

	for _, want := range expectedTypes {
		if !seen[want] {
			t.Errorf("%s is not registered", want)
		}
	}
	for got := range seen {
		if !contains(expectedTypes, got) {
			t.Errorf("%s is registered but not expected (update expectedTypes and the docs)", got)
		}
	}
}

func TestProviderSchemaValidates(t *testing.T) {
	ctx := context.Background()
	p := New("test", "none")()
	var resp fwprovider.SchemaResponse
	p.Schema(ctx, fwprovider.SchemaRequest{}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("schema diagnostics: %v", resp.Diagnostics)
	}
	if diags := resp.Schema.ValidateImplementation(ctx); diags.HasError() {
		t.Fatalf("schema implementation: %v", diags)
	}
	for _, f := range p.Resources(ctx) {
		r := f()
		var md resource.MetadataResponse
		r.Metadata(ctx, resource.MetadataRequest{ProviderTypeName: "mihari"}, &md)
		var sr resource.SchemaResponse
		r.Schema(ctx, resource.SchemaRequest{}, &sr)
		if sr.Diagnostics.HasError() {
			t.Errorf("%s schema: %v", md.TypeName, sr.Diagnostics)
		}
		if diags := sr.Schema.ValidateImplementation(ctx); diags.HasError() {
			t.Errorf("%s schema implementation: %v", md.TypeName, diags)
		}
		if strings.TrimSpace(sr.Schema.MarkdownDescription) == "" {
			t.Errorf("%s has no MarkdownDescription (it becomes the registry page)", md.TypeName)
		}
	}
	for _, f := range p.DataSources(ctx) {
		d := f()
		var md datasource.MetadataResponse
		d.Metadata(ctx, datasource.MetadataRequest{ProviderTypeName: "mihari"}, &md)
		var sr datasource.SchemaResponse
		d.Schema(ctx, datasource.SchemaRequest{}, &sr)
		if sr.Diagnostics.HasError() {
			t.Errorf("%s schema: %v", md.TypeName, sr.Diagnostics)
		}
		if diags := sr.Schema.ValidateImplementation(ctx); diags.HasError() {
			t.Errorf("%s schema implementation: %v", md.TypeName, diags)
		}
		if strings.TrimSpace(sr.Schema.MarkdownDescription) == "" {
			t.Errorf("%s has no MarkdownDescription (it becomes the registry page)", md.TypeName)
		}
	}
}

func contains(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}
