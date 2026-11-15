package core

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/plugins/sqlite"
	"github.com/emersion/go-imap/v2"
	"github.com/godwit-email/godwit/core/mailsync"
	"github.com/godwit-email/godwit/core/store"
)

// Folder roles in Godwit: sent is where the outbox files sent mail; trash, junk
// and archive are where Delete and MoveToRole move mail; drafts only picks the
// server folder the local drafts view stands in for (drafts stay local, nothing
// is appended there). ListFolders shows each role on the folder holding it.

// PurgeDays are the purge periods offered: never, a day, a week and a month.
var PurgeDays = []int{0, 1, 7, 30}

// CreateFolder creates a mail folder on the account's IMAP server (CREATE) and
// mirrors it into the folders table, so it shows at once and its mail syncs
// from the next round on. An existing name is not an error: its folder comes
// back. The worker wakes to mirror the new mailbox's uidvalidity and counts.
func (s *Service) CreateFolder(ctx context.Context, accountID int64, name string) (int64, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return 0, errors.New("folder name cannot be empty")
	}
	if strings.EqualFold(name, "inbox") {
		return 0, errors.New("INBOX is the server's, it cannot be created")
	}
	s.editMu.Lock()
	defer s.editMu.Unlock()
	rows, err := s.db.Query(ctx, "SELECT id FROM folders WHERE account_id = ? AND name = ?", accountID, name)
	if err != nil {
		return 0, err
	}
	if len(rows.Values) > 0 { // already there, on the server or not
		return store.Int(rows.Values[0][0]), nil
	}
	c, release, _, err := s.dialAccount(ctx, accountID, nil)
	if err != nil {
		return 0, err
	}
	defer release()
	if err := c.Create(name, nil).Wait(); err != nil {
		return 0, err
	}
	var delim string
	if list, lerr := c.List("", name, nil).Collect(); lerr == nil {
		for _, d := range list {
			if d.Mailbox == name {
				delim = mailboxDelim(d)
			}
		}
	}
	res, err := s.db.Execute(ctx, "INSERT INTO folders(account_id, name, delim) VALUES (?, ?, ?) ON CONFLICT(account_id, name) DO NOTHING",
		accountID, name, delim)
	if err != nil {
		return 0, err
	}
	var id int64
	if res.Changes > 0 {
		id = res.LastInsertID
	} else { // a sync created it meanwhile
		rows, err := s.db.Query(ctx, "SELECT id FROM folders WHERE account_id = ? AND name = ?", accountID, name)
		if err != nil || len(rows.Values) == 0 {
			return 0, err
		}
		id = store.Int(rows.Values[0][0])
	}
	s.wakeWorker(accountID) // the next sync sets uidvalidity and counts, and the UI refreshes on its events
	return id, nil
}

// mailboxDelim is the folder's hierarchy delimiter, "" when flat.
func mailboxDelim(d *imap.ListData) string {
	if d.Delim == 0 {
		return ""
	}
	return string(d.Delim)
}

// DeleteFolder deletes a mail folder on the account's IMAP server (DELETE) and
// drops its row, whose cascade removes the messages it mirrors. The folder must
// be empty and hold no role (trash, junk, sent, drafts or archive): mail inside
// would be expunged with it, and a role's folder is where moves and purges land.
// INBOX cannot be deleted. The worker wakes so the UI drops the row at once.
func (s *Service) DeleteFolder(ctx context.Context, accountID, folderID int64) error {
	s.editMu.Lock()
	defer s.editMu.Unlock()
	rows, err := s.db.Query(ctx, "SELECT name, local, role, role_override FROM folders WHERE id = ? AND account_id = ?", folderID, accountID)
	if err != nil {
		return err
	}
	if len(rows.Values) == 0 {
		return fmt.Errorf("folder %d not found in account %d", folderID, accountID)
	}
	name, local := store.Str(rows.Values[0][0]), store.Int(rows.Values[0][1])
	if store.Str(rows.Values[0][2]) != "" || store.Str(rows.Values[0][3]) != "" || strings.EqualFold(name, "inbox") {
		return fmt.Errorf("folder %q holds a role (trash, junk, sent, drafts or archive) and cannot be deleted", name)
	}
	if local != 0 {
		return fmt.Errorf("folder %q is a local archive folder, not on the server", name)
	}
	rows, err = s.db.Query(ctx, "SELECT count(*) FROM messages WHERE folder_id = ?", folderID)
	if err != nil {
		return err
	}
	if n := store.Int(rows.Values[0][0]); n > 0 {
		return fmt.Errorf("folder %q still holds %d messages: move them out first", name, n)
	}
	c, release, _, err := s.dialAccount(ctx, accountID, nil)
	if err != nil {
		return err
	}
	defer release()
	if err := c.Delete(name).Wait(); err != nil {
		return err
	}
	if _, err := s.db.Execute(ctx, "DELETE FROM folders WHERE id = ?", folderID); err != nil {
		return err
	}
	s.wakeWorker(accountID)
	return nil
}

// RenameFolder renames a mail folder on the account's IMAP server (RENAME) and
// updates the mirrored rows. The row keeps its id, role and messages, so moves
// queued for it and rules that act on it keep working; its subfolders move with
// it, as IMAP renames a hierarchy. Roles and INBOX stay fixed: the server's
// special folders are named by detection, not by choice. The worker wakes so
// the UI and the next sync's LIST follow at once.
func (s *Service) RenameFolder(ctx context.Context, accountID, folderID int64, newName string) error {
	newName = strings.TrimSpace(newName)
	if newName == "" {
		return errors.New("folder name cannot be empty")
	}
	if strings.EqualFold(newName, "inbox") {
		return errors.New("INBOX is the server's, a folder cannot take its name")
	}
	s.editMu.Lock()
	defer s.editMu.Unlock()
	rows, err := s.db.Query(ctx, "SELECT name, delim, local, role, role_override FROM folders WHERE id = ? AND account_id = ?", folderID, accountID)
	if err != nil {
		return err
	}
	if len(rows.Values) == 0 {
		return fmt.Errorf("folder %d not found in account %d", folderID, accountID)
	}
	name, delim := store.Str(rows.Values[0][0]), store.Str(rows.Values[0][1])
	if store.Int(rows.Values[0][2]) != 0 {
		return fmt.Errorf("folder %q is a local archive folder, not on the server", name)
	}
	if store.Str(rows.Values[0][3]) != "" || store.Str(rows.Values[0][4]) != "" || strings.EqualFold(name, "inbox") {
		return fmt.Errorf("folder %q holds a role (trash, junk, sent, drafts or archive) and cannot be renamed", name)
	}
	if name == newName {
		return nil // nothing to do, and no server round-trip
	}
	rows, err = s.db.Query(ctx, "SELECT id FROM folders WHERE account_id = ? AND name = ?", accountID, newName)
	if err != nil {
		return err
	}
	if len(rows.Values) > 0 {
		return fmt.Errorf("folder %q already exists", newName)
	}
	// The children first, in Go: LIKE would need escaping for names with % or _.
	prefix := name + delim
	rows, err = s.db.Query(ctx, "SELECT id, name FROM folders WHERE account_id = ? AND substr(name, 1, ?) = ?",
		accountID, len(prefix), prefix)
	if err != nil {
		return err
	}
	c, release, _, err := s.dialAccount(ctx, accountID, nil)
	if err != nil {
		return err
	}
	defer release()
	if err := c.Rename(name, newName, nil).Wait(); err != nil {
		return err
	}
	stmts := []sqlite.Statement{{SQL: "UPDATE folders SET name = ? WHERE id = ?", Args: []any{newName, folderID}}}
	for _, r := range rows.Values {
		child := newName + strings.TrimPrefix(store.Str(r[1]), prefix)
		stmts = append(stmts, sqlite.Statement{SQL: "UPDATE folders SET name = ? WHERE id = ?", Args: []any{child, store.Int(r[0])}})
	}
	if _, err := s.db.Transaction(ctx, stmts); err != nil {
		return err
	}
	s.wakeWorker(accountID)
	return nil
}

// Purge is an account's junk or trash purge. Days 0 is never. Blocked is set
// while the server lacks UIDPLUS, so the purge is skipped.
type Purge struct {
	Days    int
	Blocked bool
}

// SetRoleFolder gives role (drafts, sent, junk, trash or archive) to the folder;
// 0 leaves the account without a folder of the role. The choice survives sync;
// once the folder is gone the role follows detection again. INBOX takes no role,
// and a folder holding another role cannot take this one (junk and trash would
// purge its mail): that role moves elsewhere first.
func (s *Service) SetRoleFolder(ctx context.Context, accountID int64, role string, folderID int64) error {
	if !slices.Contains(mailsync.Roles, role) {
		return fmt.Errorf("invalid role %q", role)
	}
	s.editMu.Lock()
	defer s.editMu.Unlock()
	stmts := []sqlite.Statement{{SQL: "UPDATE folders SET role_override = '' WHERE account_id = ? AND role_override = ?", Args: []any{accountID, role}}}
	if folderID == 0 {
		stmts = append(stmts, sqlite.Statement{SQL: "UPDATE folders SET role_override = 'none' WHERE account_id = ? AND role IN (?, ?) AND role_override = ''",
			Args: []any{accountID, role, mailsync.AltRole(role)}})
	} else {
		rows, err := s.db.Query(ctx, "SELECT role FROM folders WHERE id = ? AND account_id = ?", folderID, accountID)
		if err != nil {
			return err
		}
		if len(rows.Values) == 0 {
			return fmt.Errorf("folder %d not found in account %d", folderID, accountID)
		}
		if store.Str(rows.Values[0][0]) == "inbox" {
			return errors.New("the inbox cannot take another role")
		}
		for _, other := range mailsync.Roles { // a folder holds one role: junk or trash never purges sent mail
			if other == role {
				continue
			}
			id, _, err := mailsync.RoleFolder(ctx, s.db, accountID, other)
			if err != nil {
				return err
			}
			if id == folderID {
				return fmt.Errorf("the %s folder cannot be the %s folder", other, role)
			}
		}
		stmts = append(stmts, sqlite.Statement{SQL: "UPDATE folders SET role_override = ? WHERE id = ?", Args: []any{role, folderID}})
	}
	_, err := s.db.Transaction(ctx, stmts)
	return err
}

// Purges returns the account's junk and trash purges by role.
func (s *Service) Purges(ctx context.Context, accountID int64) (map[string]Purge, error) {
	rows, err := s.db.Query(ctx, "SELECT role, days, blocked FROM purge_policies WHERE account_id = ?", accountID)
	if err != nil {
		return nil, err
	}
	out := map[string]Purge{}
	for _, role := range mailsync.PurgeRoles {
		out[role] = Purge{}
	}
	for _, r := range rows.Values {
		out[store.Str(r[0])] = Purge{Days: int(store.Int(r[1])), Blocked: store.Int(r[2]) != 0}
	}
	return out, nil
}

// SetPurge sets how many days mail stays in the account's junk or trash folder
// before it is expunged on the server; 0 is never. Any change restarts the
// clock: only mail that stays that long from now on is purged.
func (s *Service) SetPurge(ctx context.Context, accountID int64, role string, days int) error {
	if !slices.Contains(mailsync.PurgeRoles, role) {
		return fmt.Errorf("invalid purge role %q", role)
	}
	if !slices.Contains(PurgeDays, days) {
		return fmt.Errorf("invalid purge period %d", days)
	}
	folder, _, err := mailsync.RoleFolder(ctx, s.db, accountID, role)
	if err != nil {
		return err
	}
	var f any
	if folder != 0 {
		f = folder
	}
	_, err = s.db.Execute(ctx, `INSERT INTO purge_policies(account_id, role, days, since, folder_id) VALUES (?, ?, ?, unixepoch(), ?)
		ON CONFLICT(account_id, role) DO UPDATE SET days = excluded.days, since = excluded.since, folder_id = excluded.folder_id`,
		accountID, role, days, f)
	return err
}
