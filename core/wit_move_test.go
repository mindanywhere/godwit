package core

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/godwit-email/godwit/core/store"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWitMoveToFolder(t *testing.T) {
	e := newSkillEnv(t)
	ctx := t.Context()

	// A plain server folder and a local one.
	r, err := e.s.db.Execute(ctx, "INSERT INTO folders(account_id, name) VALUES (1, '农行信用卡')")
	require.NoError(t, err)
	folderID := r.LastInsertID
	_, err = e.s.db.Execute(ctx, "INSERT INTO folders(account_id, name, local) VALUES (1, 'Local shelf', 1)")
	require.NoError(t, err)

	msg1 := addMessage(t, e.s, "Statement 1", "abchina@example.com", "Bill", "", 1_700_000_100)
	msg2 := addMessage(t, e.s, "Statement 2", "abchina@example.com", "Bill 2", "", 1_700_000_200)

	// A run context whose citations 1 and 2 name msg1 and msg2.
	runCtx := context.WithValue(ctx, runKey{}, &runJob{refs: map[int64]int{msg1: 1, msg2: 2}})

	// list_folders runs and returns every account's folders.
	fs, err := e.s.listFolders(ctx, nil)
	require.NoError(t, err)
	require.NotEmpty(t, fs)

	// Prepare: a local folder is refused before approval.
	_, err = e.s.prepareMoveToFolder(runCtx, Conversation{}, json.RawMessage(`{"ids":[1],"folder_id":999999}`))
	require.Error(t, err, "no such folder")

	// Prepare and apply the move.
	p, err := e.s.prepareMoveToFolder(runCtx, Conversation{}, mustMoveJSON(t, map[string]any{
		"ids": []int{1, 2}, "folder_id": folderID,
	}))
	require.NoError(t, err)
	assert.Contains(t, p.Summary, "农行信用卡")
	assert.Contains(t, p.Summary, "2")

	var ba batchArgs
	require.NoError(t, json.Unmarshal(p.Args, &ba))
	assert.Equal(t, folderID, ba.FolderID)
	assert.Equal(t, "农行信用卡", ba.FolderName)

	_, res, _, err := e.s.applyBatchAction(ctx, Approval{ID: 1, Tool: "move_to_folder", Args: p.Args})
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"applied": 2, "action": "move_to_folder"}, res)

	rows, err := e.s.db.Query(ctx, "SELECT folder_id FROM messages WHERE id IN (?, ?)", msg1, msg2)
	require.NoError(t, err)
	require.Len(t, rows.Values, 2)
	assert.Equal(t, folderID, store.Int(rows.Values[0][0]))
	assert.Equal(t, folderID, store.Int(rows.Values[1][0]))
}

func mustMoveJSON(t *testing.T, v any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	require.NoError(t, err)
	return b
}
