package gows

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func strptr(s string) *string { return &s }

func TestNewsletterDocIDs(t *testing.T) {
	// Doc IDs are volatile across stacks; pin the design choices so an
	// accidental swap (e.g. Baileys update ID) fails loudly here.
	assert.Equal(t, "7150902998257522", mutationNewsletterUpdate)
	assert.Equal(t, "30062808666639665", queryNewsletterDelete)
}

func TestNewsletterDocIDs_Shape(t *testing.T) {
	// GraphQL persisted-query IDs are long all-digit strings; a dropped
	// digit (cf. the 15-digit delete typo) surfaces as a relay 400.
	// Every newsletter doc ID must be all digits, length >= 16.
	for name, id := range map[string]string{
		"queryNewslettersDirectoryList":   queryNewslettersDirectoryList,
		"queryNewslettersDirectorySearch": queryNewslettersDirectorySearch,
		"queryNewsletterDelete":           queryNewsletterDelete,
		"mutationNewsletterUpdate":        mutationNewsletterUpdate,
	} {
		assert.Regexp(t, `^[0-9]{16,}$`, id, "%s must be >= 16 digits", name)
	}
}

func TestBuildNewsletterUpdateVariables_Combined(t *testing.T) {
	vars := BuildNewsletterUpdateVariables("123@newsletter", NewsletterUpdate{
		Name:        strptr("new name"),
		Description: strptr("new desc"),
	})
	assert.Equal(t, "123@newsletter", vars["newsletter_id"])
	updates, ok := vars["updates"].(Map)
	require.True(t, ok, "updates must be a Map, got %T", vars["updates"])
	assert.Equal(t, "new name", updates["name"])
	assert.Equal(t, "new desc", updates["description"])
	// settings: null mirrors the Baileys update shape.
	val, present := updates["settings"]
	assert.True(t, present, "updates must carry settings:null")
	assert.Nil(t, val)
	_, hasPicture := updates["picture"]
	assert.False(t, hasPicture, "no picture field set, no picture key expected")
}

func TestBuildNewsletterUpdateVariables_DescriptionClears(t *testing.T) {
	// '' clears the description server-side; presence (not content) matters.
	vars := BuildNewsletterUpdateVariables("123@newsletter", NewsletterUpdate{
		Description: strptr(""),
	})
	updates := vars["updates"].(Map)
	assert.Equal(t, "", updates["description"])
}

func TestBuildNewsletterUpdateVariables_RemovePicture(t *testing.T) {
	vars := BuildNewsletterUpdateVariables("123@newsletter", NewsletterUpdate{
		RemovePicture: true,
	})
	updates := vars["updates"].(Map)
	assert.Equal(t, "", updates["picture"])
}

func TestBuildNewsletterUpdateVariables_Picture(t *testing.T) {
	vars := BuildNewsletterUpdateVariables("123@newsletter", NewsletterUpdate{
		PictureBase64: strptr("aGVsbG8="),
	})
	updates := vars["updates"].(Map)
	assert.Equal(t, "aGVsbG8=", updates["picture"])
}

func TestBuildNewsletterDeleteVariables(t *testing.T) {
	vars := BuildNewsletterDeleteVariables("123@newsletter")
	assert.Equal(t, Map{"newsletter_id": "123@newsletter"}, vars)
}
