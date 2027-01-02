# Repository configuration — layout and resolution

**Status: implemented**, except the copy and move dialog of section 6. This layout replaced one
schema file per type (`<scope>/.corestone/schemas/<type>.json`) and `<scope>/.corestone/workflows/`
without a migration; those directories are no longer read. Files are written through
`GET/PUT/DELETE /api/config?scope=<folder>&path=<path below config/>` (see [INSTALL.md](INSTALL.md))
or committed directly; `examples/seed.sh` sets up a complete example.

Goals:

- One place per folder: everything that defines a folder's type system lives under
  `<scope>/.corestone/config/`, so it can be reviewed, diffed and copied as a unit.
- All four artifact kinds — entries, documents, links, comments — are configured the same way.
- Definitions can be shared within a kind or belong to one type, without duplication.
- A folder can establish an independent type system (design guide §4.4, `inheritance: off`).
- The server enforces the configuration; files make clear what they are when browsing.

**Check before saving.** `POST /api/config/preview?scope=<folder>&path=<path below config/>` takes
a candidate file and writes nothing: an invalid file is refused with the reason a save would give,
a valid one answers the warnings a save would answer (references that do not resolve, such as an
icon or enumeration nobody defines), resolved against the configuration as it would then be.

**JSON Schemas.** The format of each file is also available as a JSON Schema, generated from the
definitions the server parses the files with, so it cannot fall behind what the server accepts:
every key with its meaning, what is required, the allowed values, and an example.
`GET /api/config/schema?path=<path below config/>` answers the schema for a file, and
[`docs/schemas/`](schemas/) holds the same as files, for editors: point VS Code's
`json.schemas` at them to get completion and checks in `.corestone/config/`. A schema covers one
file on its own; rules between files (a named enumeration exists, an icon is defined) are checked
by the server on save and by the preview.

**Format on disk.** Text saved through the API on a single line, as scripts and API clients send
it, is stored in the standard format: JSON indented, one value per line, with the key order kept;
icons (SVG) with one element per line, indented, attributes in their order. Text that has line
breaks has a layout its author chose and is stored exactly as sent — keys may share a line where
that reads better — and so is a file committed with Git. Either way a later change shows in the
Git history as the lines that changed. `scripts/reformat-config.sh` gives the standard format to
the files of a repository that are stored on a single line.

## 1. Layout

```
<scope>/.corestone/config/
  entries/
    types.json                          the entry types of this scope
    fields.json                         fields shared by entry types
    <type_id>-fields.json               fields of one type
    enums/<id>-enum.json                shared enumeration
    enums/<type_id>-<id>-enum.json      enumeration of one type
    workflows/<id>-workflow.json        shared workflow
    workflows/<type_id>-<id>-workflow.json
  documents/   (same structure)
  links/       (same structure)
  comments/    (same structure)
  icons/
    <name>.svg                          an icon, usable by the types of every kind
```

- The `config/` directory separates type definitions from the artifacts stored in
  `.corestone/` (`links/<guid>.json`, `comments/<guid>.json`).
- The `-fields`, `-enum` and `-workflow` suffixes are redundant with the folders on purpose: a file
  name alone says what the file is, in a file browser and in Git history.
- The `<type_id>-` prefix is optional. Without it a definition is shared by all types of the kind;
  with it, it belongs to that type. Type-specific and shared definitions sit side by side, so a
  directory listing groups them by type.
- Sharing stops at the kind directory: an enumeration needed by entry and document types exists
  once in each. Icons are the exception: `icons/` is shared by all kinds.

## 2. Files

**`types.json`** — the types of one kind in this scope, and the kind's inheritance switch:

```json
{
  "inheritance": "off",
  "types": [
    { "id": "task", "displayName": "Task", "hid": { "prefix": "TSK" },
      "presentation": { "columns": ["priority", "effort"] } }
  ]
}
```

Kind-specific properties belong here: link types carry `sourceTypes`, `targetTypes`,
`cardinality` and `reverseName`; comment types may add their own rules later.

A link type's `displayName` reads from source to target (`"verifies"`), its `reverseName` from
target to source (`"verified by"`). The relationships of an artifact show incoming links by their
reverse name, so both sides read naturally. Without one the display name serves both directions,
which suits types that read the same both ways.

`sourceTypes` and `targetTypes` restrict a link type's endpoints. Each entry is a type id, `"*"`
for any artifact, or `"<kind>/*"` for every type of one kind (`"document/*"`, `"entry/*"`; the
directory names `"documents/*"`, `"entries/*"` work too). Entries combine, so
`["requirement", "document/*"]` allows requirements and all documents. A missing or empty list
allows any artifact, so a free link type needs only an id: `{ "id": "related" }`. An unknown
kind in a pattern is rejected when the file is saved.

**Default folder** — optional, for tidiness: a project can keep the artifacts of a kind or type
in a subfolder of its own (`docs`, `requirements`). Without it an artifact is saved in the folder
it is created in.

```json
{ "defaultFolder": "items",
  "types": [ { "id": "task" }, { "id": "bug", "defaultFolder": "/triage" } ] }
```

- **Where:** `defaultFolder` at the top of `types.json` applies to every type of the kind; in a
  type entry it applies to that type. Entries and documents only: links and comments are stored
  with the artifacts they belong to.
- **Inherited** like everything else: the nearest folder that sets one wins; within a folder the
  type's own setting wins over the kind's.
- **Relative path:** resolved against the **project the artifact is created in** — the nearest
  folder at or above the current one that holds any configuration — also when the setting is
  inherited. The root sets `"items"`; creating in `projectA` (has configuration) or in
  `projectA/notes` (has none) offers `projectA/items`.
- **Leading `/`:** counted from the repository root (`"/"` is the root itself).
- **A default only:** the create dialog pre-selects the folder; the user can choose another one
  for every artifact. A variant is still offered the folder of its base. The REST interface
  saves where the request says; the effective schema of a type (`GET /api/schemas/effective`,
  `GET /api/repository/types`) carries the resolved `defaultFolder` for the folder asked about.
- **Checked:** a default folder in which the type is not available (removed there, or cut off by
  `"inheritance": "off"`) is reported as a configuration problem, since creating there is refused.

A type does not list its fields; a `fields` property in a type is refused. Which fields a type
has follows from the fields files:

**`fields.json` / `<type_id>-fields.json`** — field definitions with the Foundation's field types
(design guide §4.6). Enumeration fields reference an enumeration by id; single or multiple choice
is a property of the field, so one enumeration can back both:

```json
{ "fields": [
    { "id": "priority", "name": "Priority", "type": "enum", "enum": "priority", "required": true },
    { "id": "tags", "name": "Tags", "type": "enum", "enum": "tags", "multiple": true } ] }
```

- **Universal fields** (`fields.json`) apply to **every type of the kind** — a field such as
  `tags` or `owner` is defined once and every type has it.
- **A type's own fields** (`<type_id>-fields.json`) apply to that type only.
- **Order:** the universal fields first, then the type's own, each in the order of their file;
  where several folders contribute, the folders nearer the root come first.
- **Different for one type:** a field with the same id in `<type_id>-fields.json` replaces the
  universal field for that type, as a whole. This is how a field becomes `required` for one type
  only: a complete copy of it with `"required": true`.

**Removing what is inherited** — types and fields accumulate along the folders, so a folder can
take one out again. A removal is an entry like any other, with `"type": null`:

```json
{ "types":  [ { "id": "bug",  "type": null } ] }
{ "fields": [ { "id": "tags", "type": null } ] }
```

- In `types.json`: the inherited type is not available in this folder and below.
- In `fields.json`: the inherited field is gone for every type of the kind, in this folder and
  below.
- In `<type_id>-fields.json`: the field is gone for that type only — also a universal field of
  the same folder.
- A folder further down may define the id again; for it the removal is just the inherited state
  it replaces.
- Only an explicit `null` removes: an entry without `type` stays an error. A removal takes no
  other property.
- A removal that finds nothing to remove is saved and reported as a warning, since what it names
  may be added above later.
- Removing a type that artifacts still use is allowed; the save answers with a warning that counts
  them. They stay in the repository and are reported as artifacts of an undefined type.
- Enumerations and workflows have no removal: they are reached only through a field, and the
  nearest file replaces an inherited one whole. Remove or redefine the field instead.

A **dynamic enumeration** offers artifacts instead of a fixed list. It has a `source` in place of
options:

```json
{ "id": "product", "name": "Belongs to product", "type": "enum",
  "source": { "kind": "entry", "types": ["product"],
              "sort": ["~rank", "title"],
              "query": "" } }
```

- `kind` is `entry` or `document`; `types` names the artifact types that are offered. The options
  are all artifacts of these types in the whole repository.
- `sort` orders the options, with up to three levels. A level is a field id or a built-in field
  (`title`, `hid`, `type`, `folder`, `author`, `created`, `modified`); `~` in front sorts
  descending (`~title` is Z to A). Without it they are ordered by title.
- `query` narrows the options with the query language, for example
  `"folder:products/* AND NOT finished:true"`. It must parse when the file is saved. What it
  names is checked when the options are listed: an unknown field matches nothing and comes back
  as a warning, so a later change of the configuration does not break the field.
- The value is the chosen artifact's GUID; `multiple` stores a list. A value is checked when it is
  chosen: it must be one of the options. An artifact deleted later stays in the field and is shown as missing.
- Tables show the artifact by HID and title and sort the column by its title. The client loads the
  options from `GET /api/repository/options?type=&path=&field=`.

**`<id>-enum.json`** — options of one enumeration:

```json
{ "name": "Priority", "extendable": false,
  "options": [ { "value": "low" }, { "value": "high", "presentation": { "color": "#d6455d" } } ] }
```

**`<id>-workflow.json`** — a state machine: its states, the initial one, and the transitions
between them. Every transition has an `id`, unique in its workflow, and may have a `name`; two
transitions may lead from the same state to the same state.

```json
{ "name": "Task", "initial": "open",
  "states": [ "open", { "id": "review", "name": "In review" }, { "id": "done", "final": true } ],
  "transitions": [
    { "id": "send_to_review", "name": "Send to review", "from": "open", "to": "review" },
    { "id": "approve", "from": "review", "to": "done" },
    { "id": "waive", "name": "Close without review", "from": "review", "to": "done" } ] }
```

A workflow is used through a field of type `workflow` that names it:

```json
{ "id": "status", "name": "Status", "type": "workflow", "workflow": "task" }
```

A type may have several workflow fields, and two fields may follow the same workflow. The field's
value is written by the server only. It is an object: the state, the transition that led to it and
the state before it. A new artifact holds only the initial state.

```json
"fields": { "status": { "state": "review", "transition": "send_to_review", "previous": "open" } }
```

A client changes the state by sending the field and a transition's id
(`POST /api/artifacts/{guid}/transition` with `{"field": "status", "transition": "approve"}`, or
`transitions` in a save). Writing the value directly is refused. Searches find a workflow field
by its state like an enumeration (`field.status=review`), and by `field.status.transition` and
`field.status.previous`. A state is not inherited: every entry has its own, also an overlay, and a
workflow field cannot move to a base.

**`icons/<name>.svg`** — a 16×16 icon (`viewBox="0 0 16 16"`) that a type shows in lists, links,
dialogs and its detail view. A type selects it with `"presentation": { "icon": "<name>" }`; types
without an icon or background color show their kind's letter (E, D, L, C). Names use letters, digits, `_` and `-`.
An icon must be a well-formed SVG document of at most 64 KiB without scripts, event handlers,
embedded HTML or references to other files; it is stored byte for byte. The client loads icons from
`GET /api/icons/<name>?path=<folder>`. `examples/icons/` holds a predefined set.

Types and enum options can define the same icon presentation:

```json
"presentation": { "icon": "risk", "backgroundColor": "rgb(255 200 0 / 50%)" }
```

All presentation properties are optional. `icon` is an inherited repository icon ID, not a URL
or file name. `backgroundColor` is a non-empty CSS color string, interpreted by
the browser: hex, named colors, `rgb()`, `hsl()` and other supported CSS color
formats can be used. It colors the 16x16 icon background; without an icon, a solid
16x16 color rectangle replaces the kind letter. With neither property, the kind
letter remains the fallback.

Use `presentation` on each type, enum option and workflow state. Its optional
`color` is the foreground color: enum select text and workflow diagram state
borders retain their existing coloring; type foreground rendering is not yet
defined. The old top-level `color` is no longer used. Metadata is preserved in
effective schemas and workflow definitions. Custom enum controls render icons, foreground colors and marker backgrounds in
both editors and read-only overview cells. Multiselects show removable chips above
a searchable vertical list; long lists scroll and the control fits its layout cell.
Inherited overlay fields are read-only until explicitly overridden. Extendable
enums keep local suggestions, expanding to repository-wide matches after two
characters. Workflow icon and background rendering remains deferred.

## 3. Identifiers and file names

- Identifiers may contain letters, digits, `_`, `-` and `.` (as today). File names are
  *constructed* from identifiers — `<type_id>-<id>-enum.json` — and never split to recover them.
- Because `-` is allowed, two meanings can produce the same name (type `a` + enum `b-c` and
  type `a-b` + enum `c` both give `a-b-c-enum.json`; a shared enum `task-priority` has the name
  of task's own `priority`). Enumeration and workflow files may therefore optionally state
  `"id"` and, for type-specific definitions, `"type"`. When present, a file only matches a lookup
  whose identifiers equal them; validation warns when a name and its content disagree or when two
  files claim the same identity. Without them, the file name decides.
- Type identifiers are unique across all four kinds: link rules and reference fields name types
  without a kind. A second definition of the same id under another kind is a configuration error.

## 4. Resolution

All lookups walk the folder lineage of the artifact, **nearest folder first**, towards the root.

- **Inheritance.** Each kind's `types.json` may set `"inheritance": "off"`. For that kind,
  everything defined above the folder is ignored — types, fields, enumerations and workflows — in
  the folder and all folders below it. Other kinds keep inheriting: a task folder can cut off the
  root's entry types and still use the root's link and comment types.
- **Kinds without types.** A kind is available in a folder only if at least one type of that kind
  is visible there. There are no built-in types: without a comment type, a folder has no comments;
  without a link type, no links — the same for entries and documents.
- **Types.** The types visible in a folder are those of every `types.json` of the kind on the
  lineage, up to the cut-off. A type entry is replaced **whole**: where several levels define
  the same type id, the nearest entry gives all of the type's properties (`displayName`, `hid`,
  `presentation`, a link type's endpoints, …) and nothing is merged in from above. To change one
  property of an inherited type in a folder, copy the complete entry there and change the copy.
  Fields do not belong to the entry and keep accumulating (next point). An entry with
  `"type": null` removes the inherited type (§2).
- **Fields of a type** are the universal fields of its kind and the type's own, from every folder
  on the lineage (§2). A definition replaces another with the same id as a whole: the nearer
  folder wins; within one folder `<type_id>-fields.json` wins over `fields.json`. The same order
  applies to removals (`"type": null`, §2): a removal is the nearer entry that wins.
- **Enumerations and workflows** referenced by id: in each folder, `<type_id>-<id>` first, then
  the shared `<id>`; the first folder on the lineage that has either wins.
- **Icons** resolve by name from the artifact's folder, nearest folder first, so any folder can add
  icons or replace one for itself and everything below. Icons are always inherited:
  `"inheritance": "off"` does not cut them off. A type naming an icon that is not defined where the
  type is defined is reported like any other dangling reference.
- **Invalid files** (not valid JSON, unknown field type, dangling reference) are ignored and
  reported: the repository status lists them and the client shows them in a banner. Because
  resolution depends on location, a reference can be valid in one folder and dangling in another;
  validation reports such problems per folder.

### Where an entry comes from

`GET /api/config/effective?scope=<folder>` answers what is in effect in a folder and why — the
same resolution, told with its reasons. For each kind it lists the types in effect and, per type,
its fields in their order. Every entry carries:

- `file` and `folder`: the configuration file providing the entry in effect;
- `history`: every file with an entry for the id, from the root down. The last one decides; the
  ones before it are replaced by it.

Removed entries are listed apart (`removedTypes`, and `removedFields` per type), with the same
history ending in the removal. A field also says whether it is `universal`, and which file
provides the enumeration or workflow it names. `inheritanceOff` names the folder that cuts the
kind off, if any.

```json
{ "id": "priority", "file": "team/.corestone/config/entries/fields.json", "folder": "team",
  "history": [ { "file": ".corestone/config/entries/task-fields.json", "folder": "" },
               { "file": "team/.corestone/config/entries/fields.json", "folder": "team" } ],
  "universal": true }
```

**Nearer wins over more specific.** In the example a universal field of `team` replaces the field
that the root defines for `task` alone. That is the rule, and it can surprise the author of the
universal field, so saving a `fields.json` answers with a warning naming the types concerned:
`universal field "priority" replaces type-specific definitions from higher up for: task`. The
warning belongs to the save; it is not kept as a problem of the repository.

## 5. Enforcement

The server enforces the effective configuration at the artifact's location:

- Creating, retyping or moving an artifact into a folder where its type is not defined is
  rejected. This applies to links and comments as well.
- Adding or changing a field the type does not define is rejected. Fields already present in an
  artifact but no longer defined — for example after a field was removed from the configuration —
  are kept unchanged on save, shown read-only by the client, and may be deleted.
- Field values are validated against their definitions (field type, enumeration options unless
  extendable, reference targets).
- Required fields are enforced on every save, including fields made required after an artifact was
  created: such an artifact can only be saved once the field is filled.
- **Extendable enumerations:** values outside the options are stored only in the artifact; the
  enumeration file is not changed. Autocomplete offers the configured options plus the values in
  use, read from the projection's field index.
- Header clicks retain up to three sort levels. A new column becomes primary, with previous
  columns breaking ties. Clicking the primary reverses it; promoting a secondary preserves its
  direction. Only the primary indicator is shown, and the sort order is remembered locally.
- **Links overview:** From, Role and To precede the defined link fields. Endpoints show their
  current HID, or their full GUID when no HID exists. Author, Created and Updated follow the
  link fields. Author is the Git author of the creation commit (also for existing links),
  not the author of the latest update. Endpoint links open the corresponding
  artifact without changing the current navigation scope; other cells open the link itself. Role labels use the scoped link type display name.
- **Comments overview:** the first columns are the comment type's icon (hover shows its name) and a
  kind icon (E, D, L, or C for a reply) whose hover text names what the comment is on; both sort.
  Then follow On (the subject; a link shows as From → role → To), an excerpt (the first non-blank
  line), Author, the comment fields, Created and a Details button that opens the comment itself.
  Clicking a row opens the subject at its Comments section. The newest comments are loaded first.
- **Overview sorting:** enumeration columns use the configured option sequence, reversed for
  descending order, rather than alphabetical order. Multiple-choice fields sort by their highest
  selected option in that sequence, regardless of selection order. Unlisted values follow configured
  options and sort alphabetically (reversed when descending); empty cells stay last in both directions.
  Text and numeric columns keep their natural and numeric ordering. Each row uses its own folder's
  effective schema, including scoped option orders, type labels and declared columns, even when
  a search or subtree view combines artifacts with the same type name from different scopes.
- **Workflow sorting:** workflow fields and the overview's State column use the sequence of the
  workflow's `states` list, reversed for descending order, not state names or transitions.
  The State column compares the type's workflow fields in the order of its fields, using
  subsequent ones to break ties. Definitions are loaded for each artifact's folder and type. Unlisted
  states follow defined states; missing states stay last in both directions.
- Direct Git pushes cannot be refused. Violations they introduce are reported by the validation
  service (`unknown-type`, `undeclared-field`) and surfaced in the client.

This is schema conformance, which belongs to the Foundation; business validation stays with
server-side extensions (design guide §4.11).

## 6. Copying and moving configuration (planned)

Copying or moving a folder whose configuration depends on definitions above it triggers an
analysis of what would no longer resolve at the destination, and the client offers:

1. **Clone the complete settings** — write the effective configuration (inherited and local) into
   the destination and set `inheritance: off`; the copy is self-contained.
2. **Keep only local definitions** — set `inheritance: off` at the destination; values of fields
   that are no longer defined are removed (or, alternatively, kept as undefined fields shown
   read-only — to be decided).
3. **Ignore** — leave the gaps; validation reports them.

The analysis is a dry run of the resolution above against the destination path. Copies or moves
made directly in Git bypass it; validation remains the safety net.

## 7. Seed data

`examples/seed.sh` is rewritten for this layout. Besides the demo requirements domain it sets up
the dogfooding task tracker in `corestone_tasks/`: entry types cut off from the root
(`"inheritance": "off"` in `entries/types.json`), the `task` type with its fields and
enumerations, and the `task` workflow.
