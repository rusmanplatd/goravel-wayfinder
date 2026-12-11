package wayfinder

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseHandler(t *testing.T) {
	tests := []struct {
		name         string
		raw          string
		modulePrefix string
		want         *ParsedHandler
	}{
		{
			name:         "pointer receiver controller method with -fm",
			raw:          "goravel/app/http/controllers.(*PostController).Show-fm",
			modulePrefix: "goravel",
			want: &ParsedHandler{
				Raw:            "goravel/app/http/controllers.(*PostController).Show",
				PackagePath:    "app/http/controllers",
				Controller:     "PostController",
				Method:         "show",
				OriginalMethod: "Show",
			},
		},
		{
			name:         "value receiver controller method",
			raw:          "github.com/acme/blog/app/http/controllers.UserController.GetProfile-fm",
			modulePrefix: "github.com/acme/blog",
			want: &ParsedHandler{
				Raw:            "github.com/acme/blog/app/http/controllers.UserController.GetProfile",
				PackagePath:    "app/http/controllers",
				Controller:     "UserController",
				Method:         "getProfile",
				OriginalMethod: "GetProfile",
			},
		},
		{
			name:         "reserved keyword method name is escaped",
			raw:          "goravel/app/http/controllers.(*PostController).Delete-fm",
			modulePrefix: "goravel",
			want: &ParsedHandler{
				Raw:            "goravel/app/http/controllers.(*PostController).Delete",
				PackagePath:    "app/http/controllers",
				Controller:     "PostController",
				Method:         "deleteMethod",
				OriginalMethod: "Delete",
			},
		},
		{
			name:         "package-level function",
			raw:          "goravel/app/http/controllers.HealthCheck",
			modulePrefix: "goravel",
			want: &ParsedHandler{
				Raw:            "goravel/app/http/controllers.HealthCheck",
				PackagePath:    "app/http/controllers",
				Controller:     "",
				Method:         "healthCheck",
				OriginalMethod: "HealthCheck",
			},
		},
		{
			name:         "anonymous closure is skipped",
			raw:          "goravel/routes.Web.func1",
			modulePrefix: "goravel",
			want:         nil,
		},
		{
			name:         "nested closure is skipped",
			raw:          "goravel/routes.Web.func1.2",
			modulePrefix: "goravel",
			want:         nil,
		},
		{
			name:         "empty handler is skipped",
			raw:          "",
			modulePrefix: "goravel",
			want:         nil,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ParseHandler(tc.raw, tc.modulePrefix)
			if tc.want == nil {
				assert.Nil(t, got)
				return
			}
			require.NotNil(t, got)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestToCamelCaseAndReserved(t *testing.T) {
	assert.Equal(t, "show", ToCamelCase("Show"))
	assert.Equal(t, "getUser", ToCamelCase("GetUser"))
	assert.Equal(t, "httpHandler", ToCamelCase("HTTPHandler"))
	assert.Equal(t, "userID", ToCamelCase("UserID"))
	assert.Equal(t, "id", ToCamelCase("ID"))
	assert.Equal(t, "userProfile", ToCamelCase("user-profile"))
	assert.Equal(t, "userProfile", ToCamelCase("user_profile"))

	assert.Equal(t, "deleteMethod", SanitizeIdentifier("Delete"))
	assert.Equal(t, "importMethod", SanitizeIdentifier("Import"))
	assert.Equal(t, "defaultMethod", SanitizeIdentifier("default"))
	assert.Equal(t, "_123test", SanitizeIdentifier("123test"))
}
