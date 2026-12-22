// Package tfconv holds the shared conversions between terraform-plugin-framework
// attribute values and the plain Go values used by api_client payloads.
package tfconv

import (
	"context"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Known reports whether v is neither null nor unknown.
func Known(v attr.Value) bool {
	return !v.IsNull() && !v.IsUnknown()
}

// BoolIsTrue reports whether b is known and true.
func BoolIsTrue(b types.Bool) bool {
	return Known(b) && b.ValueBool()
}

// StringIsSet reports whether s is known and non-empty.
func StringIsSet(s types.String) bool {
	return Known(s) && s.ValueString() != ""
}

func stringElements(elems []attr.Value) []string {
	out := make([]string, 0, len(elems))
	for _, e := range elems {
		if v, ok := e.(types.String); ok && Known(v) {
			out = append(out, v.ValueString())
		}
	}
	return out
}

func stringValues(values []string) []attr.Value {
	elems := make([]attr.Value, len(values))
	for i, v := range values {
		elems[i] = types.StringValue(v)
	}
	return elems
}

// SetToStringSlice converts a types.Set of strings to a Go slice.
// Null and unknown sets become nil (omitted from the JSON payload).
func SetToStringSlice(s types.Set) []string {
	if !Known(s) {
		return nil
	}
	return stringElements(s.Elements())
}

// SetToStringSliceNonNull is SetToStringSlice but never returns nil: a null,
// unknown, or empty set becomes []string{}. See ListToStringSliceNonNull.
func SetToStringSliceNonNull(s types.Set) []string {
	if out := SetToStringSlice(s); out != nil {
		return out
	}
	return []string{}
}

// ListToStringSlice converts a types.List of strings to a Go slice.
// Null and unknown lists become nil (omitted from the JSON payload).
func ListToStringSlice(l types.List) []string {
	if !Known(l) {
		return nil
	}
	return stringElements(l.Elements())
}

// ListToStringSliceNonNull is ListToStringSlice but never returns nil: a null,
// unknown, or empty list becomes []string{}. Use it for payloads that must
// always serialize the field as [] — e.g. partial-update endpoints where an
// omitted key keeps its remote value, so clearing a list requires sending [].
func ListToStringSliceNonNull(l types.List) []string {
	if out := ListToStringSlice(l); out != nil {
		return out
	}
	return []string{}
}

// StringSliceToSet maps an API string slice to a set: empty becomes null.
func StringSliceToSet(values []string) types.Set {
	if len(values) == 0 {
		return types.SetNull(types.StringType)
	}
	return types.SetValueMust(types.StringType, stringValues(values))
}

// StringSliceToSetPreserveNull maps an API string slice back to a set in
// state. When the API returns empty and the prior state was null (attribute not
// configured), null is preserved to avoid a perpetual null-vs-[] diff; a
// configured attribute keeps an empty set, not null.
func StringSliceToSetPreserveNull(prior types.Set, values []string) types.Set {
	if len(values) == 0 && prior.IsNull() {
		return types.SetNull(types.StringType)
	}
	return types.SetValueMust(types.StringType, stringValues(values))
}

// StringSliceToListPreserveNull is StringSliceToSetPreserveNull for lists.
func StringSliceToListPreserveNull(prior types.List, values []string) types.List {
	if len(values) == 0 && prior.IsNull() {
		return types.ListNull(types.StringType)
	}
	return types.ListValueMust(types.StringType, stringValues(values))
}

// StringOrNull maps optional API strings: empty string becomes null.
func StringOrNull(v string) types.String {
	if v == "" {
		return types.StringNull()
	}
	return types.StringValue(v)
}

// StringPtrOrNull maps an optional API string pointer: nil or empty becomes null.
func StringPtrOrNull(v *string) types.String {
	if v == nil {
		return types.StringNull()
	}
	return StringOrNull(*v)
}

// BoolPtrOrNull maps an optional API bool pointer: nil becomes null.
func BoolPtrOrNull(v *bool) types.Bool {
	if v == nil {
		return types.BoolNull()
	}
	return types.BoolValue(*v)
}

// StringListFromAPI maps an API string slice to a list. nil becomes null;
// an empty slice becomes an empty list (not null).
func StringListFromAPI(ctx context.Context, values []string) (types.List, diag.Diagnostics) {
	if values == nil {
		return types.ListNull(types.StringType), nil
	}
	return types.ListValueFrom(ctx, types.StringType, values)
}

// StringSetFromAPIPreserveNull maps an API string slice back to a set in
// state, preserving null when the API returns empty and the prior state was
// null. See StringSliceToSetPreserveNull.
func StringSetFromAPIPreserveNull(ctx context.Context, prior types.Set, values []string) (types.Set, diag.Diagnostics) {
	if len(values) == 0 {
		if prior.IsNull() {
			return types.SetNull(types.StringType), nil
		}
		// a nil slice would convert to a null set; the attribute was
		// configured, so state must hold an empty set, not null
		values = []string{}
	}
	return types.SetValueFrom(ctx, types.StringType, values)
}

// Int64ToAPIPtr converts an optional types.Int64 to a pointer.
// Null and unknown values become nil (omitted from the JSON payload).
func Int64ToAPIPtr(v types.Int64) *int64 {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	value := v.ValueInt64()
	return &value
}

// Int64FromAPIPtr maps an optional API integer back to state: nil becomes null.
func Int64FromAPIPtr(v *int64) types.Int64 {
	if v == nil {
		return types.Int64Null()
	}
	return types.Int64Value(*v)
}

// NormalizeEndTime returns the end_time value to store in state. The server
// reformats end_time into the organization's UTC offset (e.g. "...Z" comes
// back as "...+03:00"), so when the two strings denote the same instant the
// configured/prior value is kept — end_time is Optional (non-Computed) and
// must match the planned value after apply.
func NormalizeEndTime(current types.String, serverValue string) types.String {
	if serverValue == "" {
		return types.StringNull()
	}
	if current.IsNull() || current.IsUnknown() {
		return types.StringValue(serverValue)
	}
	prior, priorErr := time.Parse(time.RFC3339, current.ValueString())
	remote, remoteErr := time.Parse(time.RFC3339, serverValue)
	if priorErr == nil && remoteErr == nil && prior.Equal(remote) {
		return current
	}
	return types.StringValue(serverValue)
}
