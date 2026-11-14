package core

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWitPrepareCreateFolder(t *testing.T) {
	e := newSkillEnv(t)
	ctx := context.WithValue(t.Context(), runKey{}, &runJob{})

	// A valid proposal names the account and the folder.
	p, err := e.s.prepareCreateFolder(ctx, Conversation{}, mustMoveJSON(t, map[string]any{"account_id": 1, "name": " 农行信用卡 "}))
	require.NoError(t, err)
	assert.Equal(t, "folder", p.TargetKind)
	assert.Contains(t, p.Summary, "农行信用卡")
	var args map[string]any
	require.NoError(t, json.Unmarshal(p.Args, &args))
	assert.Equal(t, "农行信用卡", args["name"], "the name is trimmed")

	// Refusals before approval: empty, INBOX, unknown account.
	for name, raw := range map[string]string{
		"empty":         `{"account_id":1,"name":"  "}`,
		"inbox":         `{"account_id":1,"name":"INBOX"}`,
		"no account":    `{"account_id":99,"name":"X"}`,
		"not even json": `}`,
	} {
		_, err := e.s.prepareCreateFolder(ctx, Conversation{}, json.RawMessage(raw))
		require.Error(t, err, name)
	}
}
