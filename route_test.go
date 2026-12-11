package wayfinder

import (
	"testing"

	contractshttp "github.com/goravel/framework/contracts/http"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNormalizeRoutes(t *testing.T) {
	infos := []contractshttp.Info{
		{
			Method:  contractshttp.MethodStatic,
			Path:    "/public",
			Handler: "",
		},
		{
			Method:  contractshttp.MethodStaticFile,
			Path:    "/favicon.ico",
			Handler: "",
		},
		{
			Method:  contractshttp.MethodGet + "|" + contractshttp.MethodHead,
			Path:    "/posts/{id}",
			Name:    "posts.show",
			Handler: "goravel/app/http/controllers.(*PostController).Show-fm",
		},
		{
			Method:  contractshttp.MethodPut,
			Path:    "/posts/{id}",
			Name:    "posts.update",
			Handler: "goravel/app/http/controllers.(*PostController).Update-fm",
		},
		{
			Method:  contractshttp.MethodPatch,
			Path:    "/posts/{id}",
			Name:    "posts.update",
			Handler: "goravel/app/http/controllers.(*PostController).Update-fm",
		},
		{
			Method:  contractshttp.MethodResource,
			Path:    "/comments",
			Name:    "comments",
			Handler: "goravel/app/http/controllers.(*CommentController)",
		},
		{
			Method:  contractshttp.MethodAny,
			Path:    "/webhook",
			Name:    "webhook",
			Handler: "goravel/app/http/controllers.Webhook",
		},
		{
			Method:  contractshttp.MethodGet,
			Path:    "/swagger/*any",
			Name:    "swagger.index",
			Handler: "goravel/app/http/controllers.(*SwaggerController).Index-fm",
		},
		{
			Method:  contractshttp.MethodGet,
			Path:    "/debug/health",
			Name:    "debug.health",
			Handler: "goravel/routes.Web.func1",
		},
	}

	routes := NormalizeRoutes(infos, "goravel", []string{"/swagger"}, []string{"debug.*"})

	// Expected:
	// 1. posts.show (GET|HEAD)
	// 2. posts.update (merged PUT + PATCH)
	// 3..7. comments resource expanded (index, store, show, update, destroy)
	// 8. webhook (ANY -> 7 methods)
	require.Len(t, routes, 8)

	assert.Equal(t, "posts.show", routes[0].Name)
	assert.Equal(t, []string{"get", "head"}, routes[0].Methods)

	assert.Equal(t, "posts.update", routes[1].Name)
	assert.Equal(t, []string{"put", "patch"}, routes[1].Methods)

	// Resource expansion checks
	assert.Equal(t, "comments.index", routes[2].Name)
	assert.Equal(t, "/comments", routes[2].TemplateURL)
	assert.Equal(t, "index", routes[2].Handler.Method)

	assert.Equal(t, "comments.store", routes[3].Name)
	assert.Equal(t, []string{"post"}, routes[3].Methods)
	assert.Equal(t, "store", routes[3].Handler.Method)

	assert.Equal(t, "comments.show", routes[4].Name)
	assert.Equal(t, "/comments/{id}", routes[4].TemplateURL)
	assert.Equal(t, "show", routes[4].Handler.Method)

	assert.Equal(t, "comments.update", routes[5].Name)
	assert.Equal(t, []string{"put", "patch"}, routes[5].Methods)
	assert.Equal(t, "update", routes[5].Handler.Method)

	assert.Equal(t, "comments.destroy", routes[6].Name)
	assert.Equal(t, []string{"delete"}, routes[6].Methods)
	assert.Equal(t, "destroy", routes[6].Handler.Method)

	// ANY route
	assert.Equal(t, "webhook", routes[7].Name)
	assert.Len(t, routes[7].Methods, 7)
}
