package core

import (
	"context"
	"testing"

	"github.com/godwit-email/godwit/core/store"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWitPrepareRenameFolder(t *testing.T) {
	e := newSkillEnv(t)
	ctx := context.WithValue(t.Context(), runKey{}, &runJob{})

	r, err := e.s.db.Execute(ctx, "INSERT INTO folders(account_id, name, delim) VALUES (1, '旧文件夹', '/')")
	require.NoError(t, err)
	folderID := r.LastInsertID
	_, err = e.s.db.Execute(ctx, "INSERT INTO folders(account_id, name) VALUES (1, '旧文件夹/子夹')")
	require.NoError(t, err)
	_, err = e.s.db.Execute(ctx, "INSERT INTO folders(account_id, name) VALUES (1, '已占用')")
	require.NoError(t, err)
	_, err = e.s.db.Execute(ctx, "INSERT INTO folders(account_id, name, role) VALUES (1, 'Junk', 'junk')")
	require.NoError(t, err)
	rows, err := e.s.db.Query(ctx, "SELECT id FROM folders WHERE name = 'Junk'")
	require.NoError(t, err)
	junkID := store.Int(rows.Values[0][0])

	// A valid rename names the folder and the new name.
	p, err := e.s.prepareRenameFolder(ctx, Conversation{}, mustMoveJSON(t, map[string]any{"folder_id": folderID, "new_name": " 生意往来 "}))
	require.NoError(t, err)
	assert.Equal(t, "folder", p.TargetKind)
	assert.Contains(t, p.Summary, "生意往来")

	// Refusals before approval: empty name, INBOX, same name, taken name, role folder, no such folder.
	for name, args := range map[string]map[string]any{
		"empty":       {"folder_id": folderID, "new_name": "  "},
		"inbox":       {"folder_id": folderID, "new_name": "INBOX"},
		"same":        {"folder_id": folderID, "new_name": "旧文件夹"},
		"taken":       {"folder_id": folderID, "new_name": "已占用"},
		"role folder": {"folder_id": junkID, "new_name": "X"},
		"missing":     {"folder_id": 999999, "new_name": "X"},
	} {
		_, err := e.s.prepareRenameFolder(ctx, Conversation{}, mustMoveJSON(t, args))
		require.Error(t, err, name)
	}
}
