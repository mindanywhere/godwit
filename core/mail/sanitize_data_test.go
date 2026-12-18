package mail_test

import (
	"testing"

	"github.com/godwit-email/godwit/core/mail"
	"github.com/stretchr/testify/assert"
)

func TestSanitizeEmbeddedDataImage(t *testing.T) {
	png := `data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8AAAwAB/AF+gAAAAAASUVORK5CYII=`
	src := `<img src="` + png + `"><img src="data:image/svg+xml;base64,PHN2Zz48c2NyaXB0Pjwvc2NyaXB0Pjwvc3ZnPg==">`
	safe, _, _ := mail.Sanitize(src, nil, true)
	assert.Contains(t, safe, png, "a mail's own image chart survives")
	assert.NotContains(t, safe, "image/svg+xml", "SVG is not a safe image type")
	assert.NotContains(t, safe, `src="data:image/svg+xml`, "the SVG has no src")

	// Drafts keep no embedded data: images, only cid: ones the editor owns.
	assert.NotContains(t, mail.SanitizeCompose(src), "data:")
}
