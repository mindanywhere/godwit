package core

import (
	"context"
	"testing"

	"github.com/godwit-email/godwit/core/store"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRuleMoveToFolder(t *testing.T) {
	e := newSkillEnv(t)
	ctx := context.WithValue(t.Context(), runKey{}, &runJob{})

	_, err := e.s.db.Execute(ctx, "INSERT INTO folders(account_id, name) VALUES (1, '农行信用卡')")
	require.NoError(t, err)
	rows, err := e.s.db.Query(ctx, "SELECT id FROM folders WHERE name = '农行信用卡'")
	require.NoError(t, err)
	folderID := store.Int(rows.Values[0][0])

	msg := addMessage(t, e.s, "Statement", "abchina@example.com", "Bill", "", 1_700_000_100)

	// A rule without an account is refused: the folder belongs to one account.
	noAcc := RuleDoc{Version: RuleVersion, Trigger: TriggerReceive, Match: MatchAll,
		Actions: []RuleAction{{Kind: ActionMoveToFolder, FolderID: folderID}}}
	require.Error(t, e.s.validRule(ctx, noAcc))
	// So is one whose folder does not exist.
	require.Error(t, e.s.validRule(ctx, RuleDoc{Version: RuleVersion, Trigger: TriggerReceive, Match: MatchAll,
		Actions: []RuleAction{{Kind: ActionMoveToFolder, FolderID: 999999}}}))
	d := RuleDoc{Version: RuleVersion, Trigger: TriggerReceive, Account: 1, Match: MatchAll,
		Actions: []RuleAction{{Kind: ActionMoveToFolder, FolderID: folderID}}}
	require.NoError(t, e.s.validRule(ctx, d))

	// Running the rule moves the mail into the folder.
	_, ts, err := e.s.targets(ctx, []int64{msg})
	require.NoError(t, err)
	w, fail, err := e.s.ruleAction(ctx, d.Actions[0], 1, ts[0])
	require.NoError(t, err)
	require.Empty(t, fail)
	require.NotEmpty(t, w.writes)
	_, err = e.s.db.Transaction(ctx, w.writes)
	require.NoError(t, err)
	rows, err = e.s.db.Query(ctx, "SELECT folder_id FROM messages WHERE id = ?", msg)
	require.NoError(t, err)
	assert.Equal(t, folderID, store.Int(rows.Values[0][0]))

	// ruleDoes names the folder when it can.
	assert.Contains(t, ruleDoes(d, nil, "x@example.com", map[int64]string{folderID: "农行信用卡"}), "move it to the folder 农行信用卡")
}
