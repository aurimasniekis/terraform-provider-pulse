package provider

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
)

// grantsSizeLimit returns the SizeAtMost description of a resource's grants attribute.
func grantsSizeLimit(t *testing.T, r resource.Resource) string {
	t.Helper()
	var sr resource.SchemaResponse
	r.Schema(context.Background(), resource.SchemaRequest{}, &sr)
	attr, ok := sr.Schema.Attributes["grants"].(schema.SetNestedAttribute)
	if !ok {
		t.Fatalf("grants is not a set nested attribute")
	}
	if len(attr.Validators) != 1 {
		t.Fatalf("grants has %d validators, want 1", len(attr.Validators))
	}
	return attr.Validators[0].Description(context.Background())
}

func TestGrantsSizeLimits(t *testing.T) {
	if got, want := grantsSizeLimit(t, NewClientResource()), "set must contain at most 256 elements"; got != want {
		t.Errorf("client grants limit = %q, want %q", got, want)
	}
	if got, want := grantsSizeLimit(t, NewHTTPTokenResource()), "set must contain at most 64 elements"; got != want {
		t.Errorf("http token grants limit = %q, want %q", got, want)
	}
}
