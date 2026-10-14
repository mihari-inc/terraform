package telemetry

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestRotationRequested(t *testing.T) {
	cases := []struct {
		name         string
		planned, old types.String
		want         bool
	}{
		{"unset stays unset", types.StringNull(), types.StringNull(), false},
		{"first value", types.StringValue("1"), types.StringNull(), true},
		{"changed value", types.StringValue("2"), types.StringValue("1"), true},
		{"same value", types.StringValue("1"), types.StringValue("1"), false},
		{"removed", types.StringNull(), types.StringValue("1"), false},
		{"unknown", types.StringUnknown(), types.StringValue("1"), true},
		{"empty string is a value", types.StringValue(""), types.StringNull(), true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := rotationRequested(c.planned, c.old); got != c.want {
				t.Fatalf("rotationRequested(%s, %s) = %v, want %v", c.planned, c.old, got, c.want)
			}
		})
	}
}

func TestReconcileToken(t *testing.T) {
	const token = "mih_ingest_0123456789abcdef0123456789abcdef01234567"
	cases := []struct {
		name   string
		stored types.String
		prefix string
		want   types.String
	}{
		{"current token kept", types.StringValue(token), "mih_ingest_0123456…", types.StringValue(token)},
		{"ascii ellipsis", types.StringValue(token), "mih_ingest_0123456...", types.StringValue(token)},
		{"no ellipsis", types.StringValue(token), "mih_ingest_0123456", types.StringValue(token)},
		{"head and tail format", types.StringValue(token), "mih_ingest_0123…4567", types.StringValue(token)},
		{"rotated elsewhere", types.StringValue(token), "mih_ingest_ffffff0…", types.StringNull()},
		{"rotated elsewhere, head and tail", types.StringValue(token), "mih_ingest_ffff…4567", types.StringNull()},
		{"unrecognised prefix kept", types.StringValue(token), "••••", types.StringValue(token)},
		{"marker only kept", types.StringValue(token), "mih_ingest_…", types.StringValue(token)},
		{"masked prefix kept", types.StringValue(token), "mih_ingest_****…", types.StringValue(token)},
		{"masked head and tail kept", types.StringValue(token), "mih_ingest_••••4567", types.StringValue(token)},
		{"other marker kept", types.StringValue(token), "mih_live_ffffff0…", types.StringValue(token)},
		{"empty prefix kept", types.StringValue(token), "", types.StringValue(token)},
		{"null stays null", types.StringNull(), "mih_ingest_ffffff0…", types.StringNull()},
		{"unknown stays unknown", types.StringUnknown(), "mih_ingest_ffffff0…", types.StringUnknown()},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := reconcileToken(c.stored, c.prefix); !got.Equal(c.want) {
				t.Fatalf("reconcileToken = %s, want %s", got, c.want)
			}
		})
	}
}

func TestTokenFrom(t *testing.T) {
	token := "mih_ingest_abc"
	var diags diag.Diagnostics
	if got := tokenFrom(&Source{IngestToken: &token}, &diags, "telemetry source"); got.ValueString() != token || diags.HasError() || diags.WarningsCount() != 0 {
		t.Fatalf("tokenFrom = %s, diags %v", got, diags)
	}
	got := tokenFrom(&Source{ID: testID}, &diags, "telemetry source")
	if !got.IsNull() || diags.WarningsCount() != 1 || diags.HasError() {
		t.Fatalf("a missing token must give null and one warning, got %s / %v", got, diags)
	}
}

func TestMatchName(t *testing.T) {
	sources := []Source{{ID: "1", Name: "api"}, {ID: "2", Name: "api-extra"}, {ID: "3", Name: "API"}, {ID: "4", Name: "api"}}
	if got := matchName(sources, "api"); len(got) != 2 || got[0].ID != "1" || got[1].ID != "4" {
		t.Fatalf("exact, case-sensitive matches expected, got %+v", got)
	}
	if got := matchName(sources, "ap"); len(got) != 0 {
		t.Fatalf("no substring match expected, got %+v", got)
	}
}

func TestTrimmedPattern(t *testing.T) {
	for value, want := range map[string]bool{
		"a": true, "api logs": true, "multi\nline": true, "": false, " a": false, "a ": false, "\ta": false, "a\n": false,
	} {
		if got := trimmed.MatchString(value); got != want {
			t.Errorf("trimmed(%q) = %v, want %v", value, got, want)
		}
	}
}
