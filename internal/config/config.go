package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

const starterTOML = "[general]\n"

// Config is an open wicket config file with a typed view and a raw document.
type Config struct {
	path     string
	doc      *document
	profiles []Profile
	// rewrote is set when the last save could not patch the file and wrote
	// it out in full, losing its comments and formatting.
	rewrote bool
	// lostComments is set when the last save edited the file in place but
	// lost a comment inside a list.
	lostComments bool
}

// Rewrote reports whether the last save rewrote the file in full rather than
// editing it in place, so comments and formatting in it were lost.
func (c *Config) Rewrote() bool { return c.rewrote }

// LostComments reports whether the last save edited the file in place but
// could not keep a comment inside a list it changed, a profile's shares or
// monitors, other than one beside a share it removed.
func (c *Config) LostComments() bool { return c.lostComments }

// Path is the canonical config path.
func (c *Config) Path() string { return c.path }

// Profiles returns profiles in file order. Each has its own Shares, so a
// caller cannot change the loaded config by editing the slice.
func (c *Config) Profiles() []Profile {
	out := make([]Profile, len(c.profiles))
	for i, p := range c.profiles {
		out[i] = p.Clone()
	}
	return out
}

// Profile returns a named profile whose Shares are a copy.
func (c *Config) Profile(name string) (Profile, bool) {
	for _, p := range c.profiles {
		if p.Name == name {
			return p.Clone(), true
		}
	}
	return Profile{}, false
}

// Warnings are non-fatal load notes (stripped password-family keys, failed
// profile-id persistence, and similar).
func (c *Config) Warnings() []string {
	if c.doc == nil {
		return nil
	}
	out := make([]string, len(c.doc.warnings))
	copy(out, c.doc.warnings)
	return out
}

// NameTaken reports whether name is already used by another profile.
// except is the current name on edit (empty when adding).
func (c *Config) NameTaken(name, except string) bool {
	for _, p := range c.profiles {
		if p.Name == name && p.Name != except {
			return true
		}
	}
	return false
}

// Open reads an existing config file. It never creates or rewrites the file.
func Open(path string) (*Config, error) {
	canon, err := Canonical(path, "")
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(canon)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		return nil, loadError(canon, err)
	}
	return parseConfig(canon, data)
}

// OpenOrCreate is TUI bootstrap: create a starter only when the file is missing.
func OpenOrCreate(path string) (*Config, error) {
	c, err := Open(path)
	if err == nil {
		return c, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	canon, err := Canonical(path, "")
	if err != nil {
		return nil, err
	}
	if err := atomicWrite(canon, []byte(starterTOML)); err != nil {
		return nil, err
	}
	return Open(canon)
}

func parseConfig(path string, data []byte) (*Config, error) {
	doc, err := parseDocument(data)
	if err != nil {
		return nil, loadError(path, err)
	}
	profiles, err := doc.typedProfiles()
	if err != nil {
		return nil, loadError(path, err)
	}
	filled := assignMissingIDs(doc, profiles)
	c := &Config{path: path, doc: doc, profiles: profiles}
	if filled {
		// Persist immediately so a later Open (CLI connect, another process)
		// sees the same UUIDs the keyring was written under (issue #24).
		// Soft-fail: keep the in-memory ids if the write fails; a later save
		// will persist them. Hard-failing Open left the app unusable when the
		// config was only briefly unwritable. Surface the failure so a remint
		// on the next open (orphan risk) is visible.
		if err := c.persistAssignedIDs(); err != nil {
			c.doc.warnings = append(c.doc.warnings,
				fmt.Sprintf("could not persist profile ids: %v", err))
		}
	}
	return c, nil
}

// persistAssignedIDs writes backfilled ids under the config lock.
func (c *Config) persistAssignedIDs() error {
	unlock, err := c.lock()
	if err != nil {
		return err
	}
	defer unlock()
	fresh, err := openWithoutAssign(c.path)
	if err != nil {
		return fmt.Errorf("re-read config before writing profile ids: %w", err)
	}
	if !assignMissingIDs(fresh.doc, fresh.profiles) {
		c.doc, c.profiles = fresh.doc, fresh.profiles
		return nil
	}
	c.doc, c.profiles = fresh.doc, fresh.profiles
	if err := c.save(); err != nil {
		return err
	}
	// Clear Rewrote from this id backfill write so a later user save is what
	// status messages refer to.
	c.rewrote = false
	return nil
}

// assignMissingIDs gives every profile without an id a UUID and mirrors it
// into the document tables so the next save writes the key. It reports
// whether any were filled; those stay memory-only until a normal save.
func assignMissingIDs(doc *document, profiles []Profile) bool {
	filled := false
	for i := range profiles {
		if profiles[i].ID != "" {
			continue
		}
		EnsureID(&profiles[i])
		if i < len(doc.profiles) {
			doc.profiles[i] = cloneMap(doc.profiles[i])
			doc.profiles[i]["id"] = profiles[i].ID
		}
		filled = true
	}
	return filled
}

func openWithoutAssign(path string) (*Config, error) {
	canon, err := Canonical(path, "")
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(canon)
	if err != nil {
		return nil, loadError(canon, err)
	}
	doc, err := parseDocument(data)
	if err != nil {
		return nil, loadError(canon, err)
	}
	profiles, err := doc.typedProfiles()
	if err != nil {
		return nil, loadError(canon, err)
	}
	return &Config{path: canon, doc: doc, profiles: profiles}, nil
}

// Upsert validates p, inserts or replaces the profile named except (empty = add), and saves.
func (c *Config) Upsert(p Profile, except string) error {
	return c.UpsertChecked(p, except, CheckedShares{})
}

// UpsertChecked is Upsert for a profile whose shares checked covers, so they
// are not read again; see ValidateCheckedProfile.
func (c *Config) UpsertChecked(p Profile, except string, checked CheckedShares) error {
	EnsureID(&p)
	if err := ValidateCheckedProfile(p, checked); err != nil {
		return err
	}
	return c.mutate(func() error {
		if c.NameTaken(p.Name, except) {
			return &FieldError{Field: "name", Msg: "already used"}
		}
		idx := -1
		if except != "" {
			idx = c.index(except)
			if idx < 0 {
				return fmt.Errorf("profile %q not found", except)
			}
		}
		if idx >= 0 {
			c.doc.setProfile(idx, applyProfile(c.doc.profiles[idx], p))
		} else {
			c.doc.addProfile(applyProfile(nil, p))
		}
		return nil
	})
}

// Skip is a profile that AddProfiles did not write, with a short reason
// suitable for a one-line import summary.
type Skip struct {
	Name   string
	Reason string
}

// DroppedShare is a shared folder left out of a profile an import accepts,
// because a loaded config would refuse it, or a setting the import left off.
// Profile is the name the profile is imported under.
type DroppedShare struct {
	Profile string
	// Path is the folder. It is empty for a setting.
	Path string
	// Setting names the setting left off, such as "printer". It is empty for
	// a folder.
	Setting string
	Reason  string
}

// Import is a profile an import read, with the shares and settings its parser left out
// before the plan saw it. The plan reports them beside the ones it drops
// itself, under the name the profile is imported as, which only the plan
// knows once a collision is renamed.
type Import struct {
	Profile
	Refused []DroppedShare
}

// errNoSave tells mutate the edit made no change, so the file must not be written.
var errNoSave = errors.New("config: no save needed")

// AddProfiles validates each profile and appends the accepted ones in a
// single locked reload/save, by the rules of PlanProfiles against the
// reloaded config. An empty input, or an input that yields nothing to write,
// does not touch the file.
func (c *Config) AddProfiles(profiles []Import, rename bool) (added []Profile, skipped []Skip, dropped []DroppedShare, err error) {
	if len(profiles) == 0 {
		return nil, nil, nil, nil
	}
	err = c.mutate(func() error {
		added, skipped, dropped = PlanProfiles(c.profiles, profiles, rename)
		if len(added) == 0 {
			return errNoSave
		}
		for i := range added {
			// Each import gets its own keyring identity; never keep a source id.
			added[i] = FreshID(added[i])
			c.doc.addProfile(applyProfile(nil, added[i]))
		}
		return nil
	})
	return added, skipped, dropped, err
}

// PlanProfiles decides which of profiles would be added next to existing,
// without writing: invalid profiles are skipped, never written half-valid.
// A share that would not load (relative path, bad name) is dropped, and
// reported in dropped when its profile is accepted, so the summary does not
// claim every folder came across; a folder that is only missing on disk is
// kept. What the parser left out is reported the same way, first. A name
// collision is skipped unless rename is set, in which case "-2", "-3", … are
// tried until free. AddProfiles and a dry run share it.
func PlanProfiles(existing []Profile, profiles []Import, rename bool) (accepted []Profile, skipped []Skip, dropped []DroppedShare) {
	taken := make(map[string]bool, len(existing)+len(profiles))
	for _, p := range existing {
		taken[p.Name] = true
	}
	for _, in := range profiles {
		p, lost := dropUnimportableShares(in.Profile)
		// A new list: appending to Refused itself could write past its end
		// into the caller's array.
		lost = append(append([]DroppedShare(nil), in.Refused...), lost...)
		if err := validateImported(p); err != nil {
			skipped = append(skipped, Skip{Name: skipName(p), Reason: err.Error()})
			continue
		}
		if taken[p.Name] {
			if !rename {
				skipped = append(skipped, Skip{Name: p.Name, Reason: "name already used"})
				continue
			}
			p.Name = nextFreeName(p.Name, taken)
		}
		taken[p.Name] = true
		accepted = append(accepted, p)
		for _, d := range lost {
			d.Profile = p.Name
			dropped = append(dropped, d)
		}
	}
	return accepted, skipped, dropped
}

func skipName(p Profile) string {
	if p.Name != "" {
		return p.Name
	}
	if p.Host != "" {
		return p.Host
	}
	return "(unnamed)"
}

// NextFreeName returns name when no profile uses it, otherwise name-2,
// name-3, … until free. AddProfiles uses the unexported helper with its own
// taken map so a batch can claim names as it goes.
func (c *Config) NextFreeName(name string) string {
	taken := make(map[string]bool, len(c.profiles))
	for _, p := range c.Profiles() {
		taken[p.Name] = true
	}
	return nextFreeName(name, taken)
}

// nextFreeName returns name when free, otherwise name-2, name-3, … until free.
func nextFreeName(name string, taken map[string]bool) string {
	if !taken[name] {
		return name
	}
	for n := 2; ; n++ {
		cand := fmt.Sprintf("%s-%d", name, n)
		if !taken[cand] {
			return cand
		}
	}
}

// Remove deletes the named profile and saves.
func (c *Config) Remove(name string) error {
	return c.mutate(func() error {
		idx := c.index(name)
		if idx < 0 {
			return fmt.Errorf("profile %q not found", name)
		}
		c.doc.removeProfile(idx)
		return nil
	})
}

// mutate applies edit to the file's current contents and writes the result,
// all while holding the config lock.
//
// The re-read matters: a Config can be minutes old by the time the user saves
// a form, and writing the document captured at Open would erase whatever
// another editor changed in between. Taking the same lock as StateStore also
// keeps two Wicket processes from interleaving their writes.
func (c *Config) mutate(edit func() error) error {
	unlock, err := c.lock()
	if err != nil {
		return err
	}
	defer unlock()

	switch err := c.reload(); {
	case err == nil:
	case errors.Is(err, fs.ErrNotExist):
		// The file was removed while this Config was open. Recreating it is
		// what OpenOrCreate would have done, and is friendlier than refusing
		// to save the profile the user just filled in.
		fresh, perr := parseConfig(c.path, []byte(starterTOML))
		if perr != nil {
			return perr
		}
		c.doc, c.profiles = fresh.doc, fresh.profiles
	default:
		return fmt.Errorf("re-read config before saving: %w", err)
	}
	if err := edit(); err != nil {
		if errors.Is(err, errNoSave) {
			return nil
		}
		return err
	}
	if err := c.save(); err != nil {
		return err
	}
	return c.reload()
}

// save writes the document atomically at 0600. Callers must hold the lock.
func (c *Config) save() error {
	data, patched, err := c.doc.render()
	if err != nil {
		return err
	}
	if err := atomicWrite(c.path, data); err != nil {
		return err
	}
	c.rewrote = !patched
	c.lostComments = c.doc.lostComments
	return nil
}

func (c *Config) lock() (func(), error) {
	if err := os.MkdirAll(filepath.Dir(c.path), 0o700); err != nil {
		return nil, fmt.Errorf("create config directory: %w", err)
	}
	f, err := os.OpenFile(c.path+lockSuffix, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("config lock: %w", err)
	}
	if err := unix.Flock(int(f.Fd()), unix.LOCK_EX); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("config lock: %w", err)
	}
	return func() {
		_ = unix.Flock(int(f.Fd()), unix.LOCK_UN)
		_ = f.Close()
	}, nil
}

func (c *Config) reload() error {
	fresh, err := openWithoutAssign(c.path)
	if err != nil {
		return err
	}
	// Keep ids minted earlier in this process when the file still lacks
	// them. Open would otherwise mint new UUIDs and orphan keyring items
	// bound to the previous ones (issue #24).
	byName := make(map[string]string, len(c.profiles))
	for _, p := range c.profiles {
		if p.ID != "" {
			byName[p.Name] = p.ID
		}
	}
	for i := range fresh.profiles {
		if fresh.profiles[i].ID != "" {
			continue
		}
		if id, ok := byName[fresh.profiles[i].Name]; ok {
			fresh.profiles[i].ID = id
		} else {
			EnsureID(&fresh.profiles[i])
		}
		if i < len(fresh.doc.profiles) {
			fresh.doc.profiles[i] = cloneMap(fresh.doc.profiles[i])
			fresh.doc.profiles[i]["id"] = fresh.profiles[i].ID
		}
	}
	c.doc = fresh.doc
	c.profiles = fresh.profiles
	return nil
}

func (c *Config) index(name string) int {
	for i, p := range c.profiles {
		if p.Name == name {
			return i
		}
	}
	return -1
}
