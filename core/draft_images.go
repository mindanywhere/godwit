package core

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"

	"github.com/egoist/mygo/plugins/sqlite"
	"github.com/godwit-email/godwit/core/mail"
	"github.com/godwit-email/godwit/core/store"
)

// Draft body images: png, jpeg, gif or webp, sniffed (never named), at most
// SignatureImageMax bytes each and SignatureImagesMax per draft. They are
// stored per draft, content-addressed, and referenced in the body as
// cid:draft-<hash>@godwit; a sent mail carries them as inline parts. Their
// metadata (EXIF with its GPS, XMP, text) is stripped before storing. The
// same sniff/strip helpers as signature images are used on purpose.

var (
	// ErrDraftImage is a pasted image that is not png, jpeg, gif or webp, or
	// is over SignatureImageMax.
	ErrDraftImage = errors.New("a pasted image must be a png, jpeg, gif or webp of at most 512 KB")
	// ErrDraftImageCount is a draft's body with more than SignatureImagesMax images.
	ErrDraftImageCount = errors.New("a draft body has at most 4 inline images")
)

// draftImageCID is the Content-ID of a draft image's stripped bytes, in a
// namespace distinct from signatures (draft- vs sig-).
func draftImageCID(data []byte) string {
	sum := sha256.Sum256(data)
	return "draft-" + hex.EncodeToString(sum[:16]) + "@godwit"
}

// draftAssets turns the data: images of a draft's editable HTML into stored
// assets of draftID: their sources become cid:, and the statements insert the
// new ones. A cid: source stays only if known has it; any other source is
// dropped. Every image kept counts toward SignatureImagesMax. The caller
// sanitizes the result with the draft's cids kept.
func draftAssets(draftID int64, editor string, known map[string]bool) (string, []sqlite.Statement, error) {
	var stmts []sqlite.Statement
	var bad error
	seen := map[string]bool{}
	out := mail.ReplaceImages(editor, func(src string) string {
		if bad != nil {
			return ""
		}
		id := ""
		if rest, ok := strings.CutPrefix(src, "data:"); ok {
			meta, b64, _ := strings.Cut(rest, ",")
			data, err := base64.StdEncoding.DecodeString(b64)
			if !strings.HasSuffix(meta, ";base64") || err != nil {
				bad = ErrDraftImage
				return ""
			}
			ct, err := signatureImageType(data) // same sniff and 512 KB limit
			if err == nil {
				data, err = stripImageMetadata(ct, data)
			}
			if err != nil {
				bad = ErrDraftImage
				return ""
			}
			id = draftImageCID(data)
			stmts = append(stmts, sqlite.Statement{SQL: "INSERT OR IGNORE INTO draft_images(draft_id, cid, content_type, data) VALUES (?, ?, ?, ?)",
				Args: []any{draftID, id, ct, data}})
		} else if c, ok := strings.CutPrefix(src, "cid:"); ok && known[c] {
			id = c
		}
		if id == "" {
			return ""
		}
		if seen[id] = true; len(seen) > SignatureImagesMax {
			bad = ErrDraftImageCount
		}
		return "cid:" + id
	})
	if bad != nil {
		return "", nil, bad
	}
	return out, stmts, nil
}

// draftImages are draftID's stored images by Content-ID; with data false,
// without their bytes.
func (s *Service) draftImages(ctx context.Context, draftID int64, data bool) (map[string]mail.Attachment, error) {
	q := "SELECT cid, content_type, NULL FROM draft_images WHERE draft_id = ? GROUP BY cid"
	if data {
		q = "SELECT cid, content_type, data FROM draft_images WHERE draft_id = ? GROUP BY cid"
	}
	rows, err := s.db.Query(ctx, q, draftID)
	if err != nil {
		return nil, err
	}
	out := make(map[string]mail.Attachment, len(rows.Values))
	for _, r := range rows.Values {
		b, _ := r[2].([]byte)
		id := store.Str(r[0])
		out[id] = mail.Attachment{ContentID: id, ContentType: store.Str(r[1]), Data: b, Size: len(b), Inline: true}
	}
	return out, nil
}

// draftCIDs is the set of draftID's stored images' Content-IDs.
func (s *Service) draftCIDs(ctx context.Context, draftID int64) (map[string]bool, error) {
	imgs, err := s.draftImages(ctx, draftID, false)
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(imgs))
	for id := range imgs {
		out[id] = true
	}
	return out, nil
}

// unusedDraftImagesSQL deletes draftID's images its body no longer shows. The
// row itself is removed by ON DELETE CASCADE when the draft goes.
func unusedDraftImagesSQL(draftID int64, html string) sqlite.Statement {
	return sqlite.Statement{SQL: "DELETE FROM draft_images WHERE draft_id = ? AND instr(?, cid) = 0",
		Args: []any{draftID, html}}
}

// allDraftCIDs is the set of every stored draft image's Content-ID. Used by
// sanitizeDraft so a body's cid: sources survive reads and saves.
func (s *Service) allDraftCIDs(ctx context.Context) (map[string]bool, error) {
	rows, err := s.db.Query(ctx, "SELECT DISTINCT cid FROM draft_images")
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(rows.Values))
	for _, r := range rows.Values {
		out[store.Str(r[0])] = true
	}
	return out, nil
}

// allDraftImagesByCID is every stored draft image by Content-ID, with bytes.
// Content-addressed, so the same image in two drafts is one cid; a body shows
// only cids its own draft's sanitize kept.
func (s *Service) allDraftImagesByCID(ctx context.Context) (map[string]mail.Attachment, error) {
	rows, err := s.db.Query(ctx, "SELECT cid, content_type, data FROM draft_images GROUP BY cid")
	if err != nil {
		return nil, err
	}
	out := make(map[string]mail.Attachment, len(rows.Values))
	for _, r := range rows.Values {
		b, _ := r[2].([]byte)
		id := store.Str(r[0])
		out[id] = mail.Attachment{ContentID: id, ContentType: store.Str(r[1]), Data: b, Size: len(b), Inline: true}
	}
	return out, nil
}

// InlineDraftImages is html (a sanitized draft body) with its draft images as
// data: URLs, for showing only: never save it as a draft, as saving drops
// data: sources. Unknown cids (e.g. signatures) are left as they are.
func (s *Service) InlineDraftImages(ctx context.Context, html string) (string, error) {
	if len(mail.CIDs(html)) == 0 {
		return html, nil
	}
	imgs, err := s.allDraftImagesByCID(ctx)
	if err != nil {
		return "", err
	}
	return mail.ReplaceImages(html, func(src string) string {
		if !strings.HasPrefix(src, "cid:draft-") {
			return src
		}
		if a, ok := imgs[strings.TrimPrefix(src, "cid:")]; ok {
			return "data:" + a.ContentType + ";base64," + base64.StdEncoding.EncodeToString(a.Data)
		}
		return src
	}), nil
}
