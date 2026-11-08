package server

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	__ "github.com/devlikeapro/gows/proto"
)

func newsletterStrptr(s string) *string { return &s }

func requireInvalidArgument(t *testing.T, err error) {
	t.Helper()
	require.Error(t, err)
	st, ok := status.FromError(err)
	require.True(t, ok, "expected a gRPC status error, got %T (%v)", err, err)
	assert.Equal(t, codes.InvalidArgument, st.Code())
}

func TestParseNewsletterJID_Valid(t *testing.T) {
	jid, err := parseNewsletterJID("1234567890@newsletter")
	require.NoError(t, err)
	assert.Equal(t, "newsletter", jid.Server)
}

func TestParseNewsletterJID_NotNewsletter(t *testing.T) {
	_, err := parseNewsletterJID("123456789-1234567890@g.us")
	requireInvalidArgument(t, err)
}

func TestParseNewsletterJID_Malformed(t *testing.T) {
	_, err := parseNewsletterJID("")
	requireInvalidArgument(t, err)
}

func TestResolveNewsletterUpdate_NameOnly(t *testing.T) {
	update, err := resolveNewsletterUpdate(&__.UpdateNewsletterRequest{
		Name: newsletterStrptr("new name"),
	})
	require.NoError(t, err)
	require.NotNil(t, update.Name)
	assert.Equal(t, "new name", *update.Name)
	assert.Nil(t, update.Description)
	assert.Nil(t, update.PictureBase64)
	assert.False(t, update.RemovePicture)
}

func TestResolveNewsletterUpdate_EmptyDescriptionClears(t *testing.T) {
	// '' is a valid clear operation, not a missing field.
	update, err := resolveNewsletterUpdate(&__.UpdateNewsletterRequest{
		Description: newsletterStrptr(""),
	})
	require.NoError(t, err)
	require.NotNil(t, update.Description)
	assert.Equal(t, "", *update.Description)
}

func TestResolveNewsletterUpdate_RemovePicture(t *testing.T) {
	update, err := resolveNewsletterUpdate(&__.UpdateNewsletterRequest{
		RemovePicture: true,
	})
	require.NoError(t, err)
	assert.True(t, update.RemovePicture)
	assert.Nil(t, update.PictureBase64)
}

func TestResolveNewsletterUpdate_NoFieldSet(t *testing.T) {
	_, err := resolveNewsletterUpdate(&__.UpdateNewsletterRequest{})
	requireInvalidArgument(t, err)
}

func TestResolveNewsletterUpdate_PictureAndRemoveConflict(t *testing.T) {
	_, err := resolveNewsletterUpdate(&__.UpdateNewsletterRequest{
		Picture:       []byte("x"),
		RemovePicture: true,
	})
	requireInvalidArgument(t, err)
}

func TestResolveNewsletterUpdate_InvalidPicture(t *testing.T) {
	_, err := resolveNewsletterUpdate(&__.UpdateNewsletterRequest{
		Picture: []byte("not-an-image"),
	})
	requireInvalidArgument(t, err)
}

func encodeTestPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x * 32), G: uint8(y * 32), B: 128, A: 255})
		}
	}
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))
	return buf.Bytes()
}

func TestResolveNewsletterUpdate_ValidPicture(t *testing.T) {
	update, err := resolveNewsletterUpdate(&__.UpdateNewsletterRequest{
		Picture: encodeTestPNG(t),
	})
	require.NoError(t, err)
	require.NotNil(t, update.PictureBase64)
	assert.NotEmpty(t, *update.PictureBase64)
	assert.False(t, update.RemovePicture)
}
