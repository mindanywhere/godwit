package core

import (
	"strings"
	"testing"

	"github.com/godwit-email/godwit/core/mail"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDraftBodyImagesAreStoredAndSentInline(t *testing.T) {
	e := newSendEnv(t, false)
	img := logo(t, 7)
	d, err := e.s.NewDraft(bg, e.acc.ID, "new", 0)
	require.NoError(t, err)

	// The editor saves data: URLs; the body becomes a cid: asset reference.
	body := `<p>see</p><img src="` + dataURL("image/png", img) + `">`
	d.To = []string{"bob@example.com"}
	d.HTML = body
	d, err = e.s.SaveDraft(bg, d)
	require.NoError(t, err)
	assert.NotContains(t, d.HTML, "data:")
	cids := mail.CIDs(d.HTML)
	require.Len(t, cids, 1)
	assert.Regexp(t, `^draft-[0-9a-f]{32}@godwit$`, cids[0])
	assert.Equal(t, 1, e.count(t, "SELECT count(*) FROM draft_images WHERE draft_id = ?", d.ID))

	// Loading for the editor turns the cid back into a data: URL.
	shown, err := e.s.InlineDraftImages(bg, d.HTML)
	require.NoError(t, err)
	assert.Contains(t, shown, dataURL("image/png", img))

	// Saving the same data: again is idempotent: one stored asset, same cid.
	d.HTML = body
	d, err = e.s.SaveDraft(bg, d)
	require.NoError(t, err)
	assert.Equal(t, 1, e.count(t, "SELECT count(*) FROM draft_images WHERE draft_id = ?", d.ID))
	assert.Equal(t, cids[0], mail.CIDs(d.HTML)[0])

	// Sending carries the body image as an inline multipart/related part.
	require.NoError(t, e.s.Send(bg, d.ID))
	e.clock.Advance(UndoSendWindow)
	e.sync(t)
	got := e.smtp.Messages()
	require.Len(t, got, 1)
	assert.Contains(t, string(got[0].Data), "multipart/related")
	p, err := mail.Parse(got[0].Data)
	require.NoError(t, err)
	assert.Contains(t, p.HTML, `src="cid:`+cids[0]+`"`)
	require.Len(t, p.Attachments, 1)
	assert.Equal(t, cids[0], p.Attachments[0].ContentID)
	assert.True(t, p.Attachments[0].Inline)
	assert.Equal(t, img, p.Attachments[0].Data)
}

func TestDraftBodyImagesRejectedAndCleaned(t *testing.T) {
	e := newSendEnv(t, false)
	d, err := e.s.NewDraft(bg, e.acc.ID, "new", 0)
	require.NoError(t, err)

	// An unsupported format (bmp) is refused on save.
	d.HTML = `<p>x</p><img src="data:image/bmp;base64,Qk1=">`
	_, err = e.s.SaveDraft(bg, d)
	assert.ErrorIs(t, err, ErrDraftImage)

	// A saved image is removed when the new body no longer shows it.
	d.HTML = `<p>see</p><img src="` + dataURL("image/png", logo(t, 3)) + `">`
	d, err = e.s.SaveDraft(bg, d)
	require.NoError(t, err)
	require.Equal(t, 1, e.count(t, "SELECT count(*) FROM draft_images WHERE draft_id = ?", d.ID))
	d.HTML = `<p>no image now</p>`
	d, err = e.s.SaveDraft(bg, d)
	require.NoError(t, err)
	assert.Equal(t, 0, e.count(t, "SELECT count(*) FROM draft_images WHERE draft_id = ?", d.ID))
}

func TestDraftBodyImagesDeletedWithDraft(t *testing.T) {
	e := newSendEnv(t, false)
	d, err := e.s.NewDraft(bg, e.acc.ID, "new", 0)
	require.NoError(t, err)
	d.HTML = `<img src="` + dataURL("image/png", logo(t, 9)) + `">`
	d, err = e.s.SaveDraft(bg, d)
	require.NoError(t, err)
	require.Equal(t, 1, e.count(t, "SELECT count(*) FROM draft_images WHERE draft_id = ?", d.ID))
	require.NoError(t, e.s.DeleteDraft(bg, d.ID))
	assert.Equal(t, 0, e.count(t, "SELECT count(*) FROM draft_images WHERE draft_id = ?", d.ID))
}

func TestDraftBodyImageDoesNotTouchSignatureImage(t *testing.T) {
	e := newSendEnv(t, false)
	_, err := setSignature(t, e.s, e.acc.ID, `<p>Alice</p><img src="`+dataURL("image/png", logo(t, 2))+`">`)
	require.NoError(t, err)
	d, err := e.s.NewDraft(bg, e.acc.ID, "new", 0)
	require.NoError(t, err)
	assert.Contains(t, d.HTML, "cid:sig-", "the signature's image comes through as a sig- cid")

	d.HTML = `<p>body</p><img src="` + dataURL("image/png", logo(t, 5)) + `">` + d.HTML
	d, err = e.s.SaveDraft(bg, d)
	require.NoError(t, err)
	cids := mail.CIDs(d.HTML)
	require.Len(t, cids, 2)
	assert.True(t, strings.HasPrefix(cids[0], "draft-"), "body image gets a draft- cid")
	assert.True(t, strings.HasPrefix(cids[1], "sig-"), "signature image keeps its sig- cid")
	assert.Equal(t, 1, e.count(t, "SELECT count(*) FROM draft_images WHERE draft_id = ?", d.ID))
	assert.Equal(t, 1, e.count(t, "SELECT count(*) FROM signature_images"))
}
