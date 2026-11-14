package core

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWitPrepareDeleteFolder(t *testing.T) {
	e := newSkillEnv(t)
	ctx := context.WithValue(t.Context(), runKey{}, &runJob{})

	// An empty plain folder is deletable.
	r, err := e.s.db.Execute(ctx, "INSERT INTO folders(account_id, name) VALUES (1, '旧文件夹')")
	require.NoError(t, err)
	folderID := r.LastInsertID

	p, err := e.s.prepareDeleteFolder(ctx, Conversation{}, mustMoveJSON(t, map[string]any{"folder_id": folderID}))
	require.NoError(t, err)
	assert.Equal(t, "folder", p.TargetKind)
	assert.Contains(t, p.Summary, "旧文件夹")

	// Refusals before approval: messages inside, a role folder, no such folder.
	msg1 := addMessage(t, e.s, "Statement", "abchina@example.com", "Bill", "", 1_700_000_100)
	_, err = e.s.db.Execute(ctx, "UPDATE messages SET folder_id = ? WHERE id = ?", folderID, msg1)
	require.NoError(t, err)
	_, err = e.s.prepareDeleteFolder(ctx, Conversation{}, mustMoveJSON(t, map[string]any{"folder_id": folderID}))
	require.ErrorContains(t, err, "still holds")

	_, err = e.s.db.Execute(ctx, "INSERT INTO folders(account_id, name, role) VALUES (1, 'Junk', 'junk')")
	require.NoError(t, err)
	rows, err := e.s.db.Query(ctx, "SELECT id FROM folders WHERE name = 'Junk'")
	require.NoError(t, err)
	_, err = e.s.prepareDeleteFolder(ctx, Conversation{}, mustMoveJSON(t, map[string]any{"folder_id": rows.Values[0][0]}))
	require.ErrorContains(t, err, "holds a role")

	_, err = e.s.prepareDeleteFolder(ctx, Conversation{}, mustMoveJSON(t, map[string]any{"folder_id": 999999}))
	require.Error(t, err, "no such folder")
}
