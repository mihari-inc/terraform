package framework

import (
	"context"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/mihari-inc/terraform-provider-mihari/internal/client"
)

// ── Terraform → request (client.Opt) ───────────────────────────────────────
//
// Two flavours, matching the two kinds of optional attributes:
//
//   - Opt*      for Optional+Computed attributes (server default): a null or
//               unknown value is OMITTED so the server keeps/applies its default.
//   - Nullable* for plain Optional attributes backed by a nullable column: a
//               null value is SENT as JSON null so clearing the attribute in
//               the configuration clears it server-side (PATCH semantics).

// OptString omits null/unknown, sends a value otherwise.
func OptString(v types.String) client.Opt[string] {
	if v.IsNull() || v.IsUnknown() {
		return client.Opt[string]{}
	}
	return client.Value(v.ValueString())
}

// NullableString sends null for null, omits unknown, sends a value otherwise.
func NullableString(v types.String) client.Opt[string] {
	if v.IsUnknown() {
		return client.Opt[string]{}
	}
	if v.IsNull() {
		return client.Null[string]()
	}
	return client.Value(v.ValueString())
}

// OptInt64 omits null/unknown, sends a value otherwise.
func OptInt64(v types.Int64) client.Opt[int64] {
	if v.IsNull() || v.IsUnknown() {
		return client.Opt[int64]{}
	}
	return client.Value(v.ValueInt64())
}

// NullableInt64 sends null for null, omits unknown, sends a value otherwise.
func NullableInt64(v types.Int64) client.Opt[int64] {
	if v.IsUnknown() {
		return client.Opt[int64]{}
	}
	if v.IsNull() {
		return client.Null[int64]()
	}
	return client.Value(v.ValueInt64())
}

// OptBool omits null/unknown, sends a value otherwise.
func OptBool(v types.Bool) client.Opt[bool] {
	if v.IsNull() || v.IsUnknown() {
		return client.Opt[bool]{}
	}
	return client.Value(v.ValueBool())
}

// OptStringSet omits an unknown set; a null set is sent as [] when
// nullAsEmpty is true (Optional attribute whose absence means "none"),
// omitted otherwise (Optional+Computed attribute: keep the server default).
func OptStringSet(ctx context.Context, v types.Set, nullAsEmpty bool, diags *diag.Diagnostics) client.Opt[[]string] {
	if v.IsUnknown() {
		return client.Opt[[]string]{}
	}
	if v.IsNull() {
		if nullAsEmpty {
			return client.Value([]string{})
		}
		return client.Opt[[]string]{}
	}
	out := make([]string, 0, len(v.Elements()))
	diags.Append(v.ElementsAs(ctx, &out, false)...)
	return client.Value(out)
}

// OptStringList is OptStringSet for ordered lists.
func OptStringList(ctx context.Context, v types.List, nullAsEmpty bool, diags *diag.Diagnostics) client.Opt[[]string] {
	if v.IsUnknown() {
		return client.Opt[[]string]{}
	}
	if v.IsNull() {
		if nullAsEmpty {
			return client.Value([]string{})
		}
		return client.Opt[[]string]{}
	}
	out := make([]string, 0, len(v.Elements()))
	diags.Append(v.ElementsAs(ctx, &out, false)...)
	return client.Value(out)
}

// ── response → Terraform ───────────────────────────────────────────────────

// StringPtr maps a nullable API string; "" is treated as null so a server
// that stores an empty string does not fight a config that omits the field.
func StringPtr(p *string) types.String {
	if p == nil || *p == "" {
		return types.StringNull()
	}
	return types.StringValue(*p)
}

// Int64Ptr maps a nullable API integer.
func Int64Ptr(p *int64) types.Int64 {
	if p == nil {
		return types.Int64Null()
	}
	return types.Int64Value(*p)
}

// StringSet builds a known set (empty, never null) from API strings.
func StringSet(values []string) types.Set {
	elems := make([]attr.Value, 0, len(values))
	for _, v := range values {
		elems = append(elems, types.StringValue(v))
	}
	return types.SetValueMust(types.StringType, elems)
}

// StringList builds a known list (empty, never null) from API strings, in order.
func StringList(values []string) types.List {
	elems := make([]attr.Value, 0, len(values))
	for _, v := range values {
		elems = append(elems, types.StringValue(v))
	}
	return types.ListValueMust(types.StringType, elems)
}

// SetOrNull keeps a null configuration value null when the API returns an
// empty collection — for plain Optional set attributes where "unset" and
// "empty" mean the same thing server-side.
func SetOrNull(prior types.Set, values []string) types.Set {
	if len(values) == 0 && prior.IsNull() {
		return types.SetNull(types.StringType)
	}
	return StringSet(values)
}

// SortedCopy returns a sorted copy of values (deterministic comparisons).
func SortedCopy(values []string) []string {
	out := append([]string(nil), values...)
	sort.Strings(out)
	return out
}
