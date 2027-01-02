package foundation

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/thomdehoog/corestone/internal/gitx"
	"github.com/thomdehoog/corestone/internal/model"
	"github.com/thomdehoog/corestone/internal/ojson"
	"github.com/thomdehoog/corestone/internal/scanner"
)

// ConfigWrite is the result of storing a configuration file.
type ConfigWrite struct {
	Path string `json:"path"`
	ETag string `json:"etag"`
	// Warnings are references in the folder's configuration that do not
	// resolve yet, such as a field naming an enumeration no file defines,
	// removed types that artifacts in the folder still use, and universal
	// fields that replace a type's own definition from a folder above.
	Warnings []model.ConfigProblem `json:"warnings"`
}

// configPath validates a folder and a path below its config directory.
func configPath(scope, rel string) (string, string, error) {
	scope, err := model.CleanFolder(scope)
	if err != nil {
		return "", "", err
	}
	for _, seg := range strings.Split(rel, "/") {
		if err := model.ValidateSegment(seg); err != nil {
			return "", "", err
		}
	}
	if _, ok := model.ClassifyConfig(rel); !ok {
		return "", "", model.Invalid("%q is not a configuration file: expected <kind>/types.json, <kind>/[<type>-]fields.json, <kind>/enums/<name>-enum.json, <kind>/workflows/<name>-workflow.json, with kind entries, documents, links or comments, or icons/<name>.svg", rel)
	}
	return scope, model.ConfigPath(scope, rel), nil
}

// ConfigFile reads a configuration file at head.
func (f *Foundation) ConfigFile(ctx context.Context, scope, rel string) ([]byte, string, error) {
	_, path, err := configPath(scope, rel)
	if err != nil {
		return nil, "", err
	}
	head, err := f.Repo.Head(ctx)
	if err != nil {
		return nil, "", err
	}
	data, sha, err := f.Repo.ReadPath(ctx, head, path)
	if errors.Is(err, gitx.ErrNotFound) {
		return nil, "", fmt.Errorf("%w: %s", model.ErrNotFound, path)
	}
	return data, sha, err
}

// PutConfig stores a configuration file (docs/CONFIGURATION.md). A file
// that does not parse is rejected; references to definitions that do not
// exist yet are accepted and returned as warnings, so a configuration can
// be written one file at a time. ifMatch is the expected ETag ("" or "*"
// to skip).
func (f *Foundation) PutConfig(ctx context.Context, scope, rel string, body []byte, ifMatch string) (*ConfigWrite, error) {
	scope, path, err := configPath(scope, rel)
	if err != nil {
		return nil, err
	}
	name, parsed, err := model.ParseConfigFile(rel, body)
	if err != nil {
		return nil, err
	}
	// Text with line breaks has a layout its author chose, and is stored as
	// sent: keys may share a line where that reads better. Text on a single
	// line (what scripts and API clients send) has none and is written in the
	// repository's format: JSON indented with one value per line, icons with
	// one element per line. Either way a later change shows in the history as
	// the lines that changed.
	var obj *ojson.Object
	if bytes.Contains(bytes.TrimSpace(body), []byte("\n")) {
		// as sent
	} else if name.Role == model.RoleIcon {
		if body, err = model.FormatIcon(body); err != nil {
			return nil, err
		}
		if len(body) > model.MaxIconSize {
			return nil, model.Invalid("icon must be an SVG file of at most %d KiB", model.MaxIconSize>>10)
		}
	} else {
		if obj, err = ojson.ParseBody(body); err != nil {
			return nil, model.Invalid("%v", err)
		}
	}
	var etag string
	_, err = f.write(ctx, false, func(t *txn) (*changeset, error) {
		verb := "created"
		old, sha, err := t.f.Repo.ReadPath(t.ctx, t.head, path)
		if err == nil {
			verb = "updated"
		} else if !errors.Is(err, gitx.ErrNotFound) {
			return nil, err
		}
		if err := checkETag(ifMatch, sha); err != nil {
			return nil, err
		}
		content := body
		if obj != nil {
			content = encode(obj, ojson.DefaultStyle)
		}
		etag = gitx.BlobSHA(content)
		if bytes.Equal(content, old) {
			return &changeset{}, nil
		}
		cs := &changeset{subject: fmt.Sprintf("Configuration %s in %s %s", rel, folderName(scope), verb)}
		cs.trailer("Corestone-Op", "config")
		cs.trailer("Corestone-Path", path)
		cs.ops = []gitx.Op{{Path: path, Content: content}}
		cs.event = Event{Op: "config", Subject: path}
		return cs, nil
	})
	if err != nil {
		return nil, err
	}
	problems, err := f.DB.ConfigProblems(ctx)
	if err != nil {
		return nil, err
	}
	cfg, err := f.DB.Config(ctx)
	if err != nil {
		return nil, err
	}
	warnings, err := f.saveWarnings(ctx, cfg, problems, scope, path, name, parsed)
	if err != nil {
		return nil, err
	}
	return &ConfigWrite{Path: path, ETag: etag, Warnings: warnings}, nil
}

// ConfigAnalysis resolves the configuration in effect in a folder, with the
// file each entry comes from, what it replaces and what was removed.
func (f *Foundation) ConfigAnalysis(ctx context.Context, folder string) (*model.ConfigAnalysis, error) {
	folder, err := model.CleanFolder(folder)
	if err != nil {
		return nil, err
	}
	cfg, err := f.DB.Config(ctx)
	if err != nil {
		return nil, err
	}
	return cfg.Analysis(folder), nil
}

// configWarnings lists unresolved references reported for files of scope.
func (f *Foundation) configWarnings(ctx context.Context, scope string) ([]model.ConfigProblem, error) {
	problems, err := f.DB.ConfigProblems(ctx)
	if err != nil {
		return nil, err
	}
	return scopeProblems(problems, scope), nil
}

func scopeProblems(problems []model.ConfigProblem, scope string) []model.ConfigProblem {
	prefix := model.ConfigPath(scope, "") + "/"
	out := []model.ConfigProblem{}
	for _, p := range problems {
		if strings.HasPrefix(p.Path, prefix) {
			out = append(out, p)
		}
	}
	return out
}

// saveWarnings lists what a file, saved into a configuration, leaves worth
// a look: the folder's references that do not resolve, removed types that
// artifacts still use, and universal fields that replace a type's own
// definition from a folder above.
func (f *Foundation) saveWarnings(ctx context.Context, cfg *model.ConfigIndex, problems []model.ConfigProblem,
	scope, path string, name model.ConfigName, parsed any) ([]model.ConfigProblem, error) {
	warnings := scopeProblems(problems, scope)
	// Removing a type that artifacts still use is allowed, and said: they
	// stay in the repository, but their type is not defined there any more.
	if tf, ok := parsed.(*model.TypesFile); ok {
		var inUse map[string]map[string]int
		for _, t := range tf.Types {
			if !t.Removed {
				continue
			}
			if inUse == nil {
				var err error
				if inUse, err = f.DB.TypesInUse(ctx, scope); err != nil {
					return nil, err
				}
			}
			if n := inUse[string(name.Kind)][t.Schema.Type]; n > 0 {
				warnings = append(warnings, model.ConfigProblem{Path: path,
					Message: fmt.Sprintf("type %q is removed here, but %d artifact(s) in this folder and below still use it", t.Schema.Type, n)})
			}
		}
	}
	// A universal field that replaces a type's own definition from a folder
	// above is what the configuration says, and may not be what was meant.
	if name.Role == model.RoleFields && name.Name == "" {
		warnings = append(warnings, cfg.Shadowing(scope, name.Kind)...)
	}
	return warnings, nil
}

// PreviewConfig checks a candidate for a configuration file without writing
// it: an invalid file is refused with the reason a save would give, and a
// valid one answers the warnings a save would answer, resolved against the
// configuration as it would then be.
func (f *Foundation) PreviewConfig(ctx context.Context, scope, rel string, body []byte) ([]model.ConfigProblem, error) {
	scope, path, err := configPath(scope, rel)
	if err != nil {
		return nil, err
	}
	name, parsed, err := model.ParseConfigFile(rel, body)
	if err != nil {
		return nil, err
	}
	recs, err := f.DB.ConfigFiles(ctx, scanner.ConfigConfig, "", true)
	if err != nil {
		return nil, err
	}
	files := []model.ConfigFile{{Scope: scope, Path: rel, Data: body}}
	for _, r := range recs {
		if r.Valid && (r.Scope != scope || r.Name != rel) {
			files = append(files, model.ConfigFile{Scope: r.Scope, Path: r.Name, Data: r.Data})
		}
	}
	cfg, _ := model.NewConfigIndex(files)
	return f.saveWarnings(ctx, cfg, cfg.Problems(), scope, path, name, parsed)
}

// DeleteConfig removes a configuration file and returns the warnings that
// remain for the folder (references the file satisfied may now dangle).
func (f *Foundation) DeleteConfig(ctx context.Context, scope, rel, ifMatch string) ([]model.ConfigProblem, error) {
	scope, path, err := configPath(scope, rel)
	if err != nil {
		return nil, err
	}
	_, err = f.write(ctx, false, func(t *txn) (*changeset, error) {
		_, sha, err := t.f.Repo.ReadPath(t.ctx, t.head, path)
		if err != nil {
			if errors.Is(err, gitx.ErrNotFound) {
				return nil, fmt.Errorf("%w: %s", model.ErrNotFound, path)
			}
			return nil, err
		}
		if err := checkETag(ifMatch, sha); err != nil {
			return nil, err
		}
		cs := &changeset{subject: fmt.Sprintf("Configuration %s in %s deleted", rel, folderName(scope))}
		cs.trailer("Corestone-Op", "config")
		cs.trailer("Corestone-Path", path)
		cs.ops = []gitx.Op{{Path: path, Delete: true}}
		cs.event = Event{Op: "config", Subject: path}
		return cs, nil
	})
	if err != nil {
		return nil, err
	}
	return f.configWarnings(ctx, scope)
}

// Icon reads icon name as seen from folder: the nearest folder whose
// configuration defines icons/<name>.svg. It returns the content and its ETag.
func (f *Foundation) Icon(ctx context.Context, name, folder string) ([]byte, string, error) {
	if !model.ValidIconName(name) {
		return nil, "", model.Invalid("%q is not an icon name", name)
	}
	folder, err := model.CleanFolder(folder)
	if err != nil {
		return nil, "", err
	}
	cfg, err := f.DB.Config(ctx)
	if err != nil {
		return nil, "", err
	}
	scope, ok := cfg.IconScope(name, folder)
	if !ok {
		return nil, "", fmt.Errorf("%w: icon %q in %s", model.ErrNotFound, name, folderName(folder))
	}
	return f.ConfigFile(ctx, scope, "icons/"+name+".svg")
}

// ValidateAttachmentName checks a file name inside a GUID directory.
func ValidateAttachmentName(name string) error { return model.ValidateFileName(name) }

// PutAttachment stores a file inside an artifact's GUID directory.
func (f *Foundation) PutAttachment(ctx context.Context, guid, name string, content []byte) error {
	if err := ValidateAttachmentName(name); err != nil {
		return err
	}
	_, err := f.write(ctx, false, func(t *txn) (*changeset, error) { return t.putFile(guid, name, content) })
	return err
}

func (t *txn) putFile(guid, name string, content []byte) (*changeset, error) {
	if err := ValidateAttachmentName(name); err != nil {
		return nil, err
	}
	cur, err := t.load(guid)
	if err != nil {
		return nil, err
	}
	if !cur.Kind.IsFolderKind() {
		return nil, model.Invalid("only entries and documents can hold attachments")
	}
	path := model.ArtifactDir(cur.Loc.Folder, guid) + "/" + name
	if old, _, err := t.f.Repo.ReadPath(t.ctx, t.head, path); err == nil && bytes.Equal(old, content) {
		return &changeset{}, nil
	}
	cs := &changeset{subject: fmt.Sprintf("Attachment %s of %s stored", name, label(cur.Artifact))}
	cs.trailer("Corestone-Op", "attachment")
	cs.trailer("Corestone-Guid", guid)
	cs.ops = []gitx.Op{{Path: path, Content: content}}
	cs.event = Event{Op: "attachment", GUID: guid, Kind: string(cur.Kind)}
	return cs, nil
}

// DeleteAttachment removes a file from an artifact's GUID directory.
func (f *Foundation) DeleteAttachment(ctx context.Context, guid, name string) error {
	if err := ValidateAttachmentName(name); err != nil {
		return err
	}
	_, err := f.write(ctx, false, func(t *txn) (*changeset, error) { return t.deleteFile(guid, name) })
	return err
}

func (t *txn) deleteFile(guid, name string) (*changeset, error) {
	if err := ValidateAttachmentName(name); err != nil {
		return nil, err
	}
	cur, err := t.load(guid)
	if err != nil {
		return nil, err
	}
	path := model.ArtifactDir(cur.Loc.Folder, guid) + "/" + name
	if _, _, err := t.f.Repo.ReadPath(t.ctx, t.head, path); err != nil {
		if errors.Is(err, gitx.ErrNotFound) {
			return nil, fmt.Errorf("%w: attachment %s", model.ErrNotFound, name)
		}
		return nil, err
	}
	cs := &changeset{subject: fmt.Sprintf("Attachment %s of %s removed", name, label(cur.Artifact))}
	cs.trailer("Corestone-Op", "attachment")
	cs.trailer("Corestone-Guid", guid)
	cs.ops = []gitx.Op{{Path: path, Delete: true}}
	cs.event = Event{Op: "attachment", GUID: guid, Kind: string(cur.Kind)}
	return cs, nil
}

// Attachment reads a file from an artifact's GUID directory.
func (f *Foundation) Attachment(ctx context.Context, guid, name string) ([]byte, string, error) {
	if err := ValidateAttachmentName(name); err != nil {
		return nil, "", err
	}
	loc, err := f.DB.Locate(ctx, guid)
	if err != nil {
		return nil, "", err
	}
	head, err := f.Repo.Head(ctx)
	if err != nil {
		return nil, "", err
	}
	data, sha, err := f.Repo.ReadPath(ctx, head, model.ArtifactDir(loc.Folder, guid)+"/"+name)
	if errors.Is(err, gitx.ErrNotFound) {
		return nil, "", model.ErrNotFound
	}
	return data, sha, err
}
