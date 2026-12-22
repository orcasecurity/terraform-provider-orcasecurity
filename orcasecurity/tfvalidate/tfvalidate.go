package tfvalidate

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// atLeastOneChildSet validates that, when a nested object block is configured
// (non-null), at least one of the named child attributes is set. Unlike
// objectvalidator.AtLeastOneOf, it does NOT fire when the object itself is null,
// so the block stays optional.
type atLeastOneChildSet struct {
	attributes []string
}

func AtLeastOneChildSet(attributes ...string) validator.Object {
	return atLeastOneChildSet{attributes: attributes}
}

func (v atLeastOneChildSet) Description(_ context.Context) string {
	return fmt.Sprintf("when set, at least one of these attributes must be specified: %s", strings.Join(v.attributes, ", "))
}

func (v atLeastOneChildSet) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v atLeastOneChildSet) ValidateObject(_ context.Context, req validator.ObjectRequest, resp *validator.ObjectResponse) {
	// Block not configured, or not yet known - nothing to enforce.
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	attrs := req.ConfigValue.Attributes()
	for _, name := range v.attributes {
		val, ok := attrs[name]
		if !ok {
			continue
		}
		// Unknown value may resolve to something set - don't error early.
		if val.IsUnknown() {
			return
		}
		if !val.IsNull() {
			return
		}
	}

	resp.Diagnostics.AddAttributeError(
		req.Path,
		"Missing required attribute",
		fmt.Sprintf("At least one of %s must be specified.", strings.Join(v.attributes, ", ")),
	)
}

// exactlyOneChildSet validates that, when a nested object is configured (non-null), exactly one
// of the named child attributes is set. Unlike objectvalidator.ExactlyOneOf, it does NOT fire when
// the object itself is null.
type exactlyOneChildSet struct {
	attributes []string
}

func ExactlyOneChildSet(attributes ...string) validator.Object {
	return exactlyOneChildSet{attributes: attributes}
}

func (v exactlyOneChildSet) Description(_ context.Context) string {
	return fmt.Sprintf("when set, exactly one of these attributes must be specified: %s", strings.Join(v.attributes, ", "))
}

func (v exactlyOneChildSet) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v exactlyOneChildSet) ValidateObject(_ context.Context, req validator.ObjectRequest, resp *validator.ObjectResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	attrs := req.ConfigValue.Attributes()
	set := 0
	for _, name := range v.attributes {
		val, ok := attrs[name]
		if !ok {
			continue
		}
		if val.IsUnknown() {
			return
		}
		if !val.IsNull() {
			set++
		}
	}
	if set == 1 {
		return
	}

	resp.Diagnostics.AddAttributeError(
		req.Path,
		"Invalid attribute combination",
		fmt.Sprintf("Exactly one of %s must be specified, found %d.", strings.Join(v.attributes, ", "), set),
	)
}
