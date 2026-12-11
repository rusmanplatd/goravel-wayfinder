package wayfinder

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestExtractParameters(t *testing.T) {
	t.Run("no parameters", func(t *testing.T) {
		tmpl, params := ExtractParameters("", "/posts")
		assert.Equal(t, "/posts", tmpl)
		assert.Empty(t, params)
	})

	t.Run("root path", func(t *testing.T) {
		tmpl, params := ExtractParameters("", "/")
		assert.Equal(t, "/", tmpl)
		assert.Empty(t, params)
	})

	t.Run("required and optional brace parameters", func(t *testing.T) {
		tmpl, params := ExtractParameters("", "/users/{user}/posts/{post?}")
		assert.Equal(t, "/users/{user}/posts/{post?}", tmpl)
		assert.Equal(t, []Parameter{
			{Name: "user", OriginalName: "user", Placeholder: "{user}", Optional: false},
			{Name: "post", OriginalName: "post", Placeholder: "{post?}", Optional: true},
		}, params)
	})

	t.Run("gin colon and wildcard parameters", func(t *testing.T) {
		tmpl, params := ExtractParameters("", "/files/:bucket/*filepath")
		assert.Equal(t, "/files/{bucket}/{filepath}", tmpl)
		assert.Equal(t, []Parameter{
			{Name: "bucket", OriginalName: "bucket", Placeholder: "{bucket}"},
			{Name: "filepath", OriginalName: "filepath", Placeholder: "{filepath}", Wildcard: true},
		}, params)
	})

	t.Run("domain parameters prepended and protocol-relative", func(t *testing.T) {
		tmpl, params := ExtractParameters("{account}.example.com", "/projects/{id}")
		assert.Equal(t, "//{account}.example.com/projects/{id}", tmpl)
		assert.Equal(t, []Parameter{
			{Name: "account", OriginalName: "account", Placeholder: "{account}", IsDomain: true},
			{Name: "id", OriginalName: "id", Placeholder: "{id}", IsDomain: false},
		}, params)
	})

	t.Run("path parameter wins over same-name domain parameter", func(t *testing.T) {
		tmpl, params := ExtractParameters("{id}.example.com", "/items/{id}")
		assert.Equal(t, "//{id}.example.com/items/{id}", tmpl)
		assert.Len(t, params, 1)
		assert.False(t, params[0].IsDomain)
	})
}
