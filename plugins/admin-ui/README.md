# admin-ui — the plain admin

A text editor for the configuration files of a folder.

- **Left:** the folder tree. Folders with configuration of their own carry a mark.
- **Columns:** one per kind of artifact (entries, documents, links, comments) and one for the
  icons. Each lists its files under headings that fold. A folder's own files are shown normally;
  files it inherits are grey and name the folder they come from.
- **Editor:** choosing a file opens its text. The server checks the text as it is typed and
  says what a save would be refused for or warn about. Saving goes through the server too; what
  it refuses stays in the editor with the reason.
- **Help:** beside the editor, the keys the open file may hold, with their meaning and an example.
  It is drawn from the schema the server generates, and folds away.
- **Creating:** an inherited file opens as a copy; saving creates the folder's own file. `+` on
  a heading starts a new file. Removing a folder's file brings the inherited one back.

It is a frontend plugin (see [../README.md](../README.md)) and meant to be read: about 750 lines
of TypeScript without a framework.

| File | What it does |
|---|---|
| `index.html` | The page. Loads `styles.css` and `main.js` by relative address. |
| `src/api.ts` | The API calls: folders, configuration files, a file's text, saving and removing. |
| `src/model.ts` | The rules: which files apply to a folder, which are inherited, what a new file starts with. No DOM. |
| `src/main.ts` | The page: address, loading, saving, drawing. |
| `src/icons.ts` | The pictograms of the kinds, as SVG markup. |
| `src/help.ts` | The help beside the editor: draws a JSON Schema as a list of keys. |
| `src/dom.ts` | A helper that builds elements and inserts text as text. |
| `src/styles.css` | The look, light and dark. |
| `build.mjs` | Bundles `src/main.ts` and copies the static files into `dist/`. |

## Build

```sh
npm install
npm run build      # or: npm run watch
```

`dist/` is what `../frontends.json` names as the plugin's `dir`.

## The API it uses

| Call | For |
|---|---|
| `GET /api/repository/tree?path=` | The folders inside a folder, and whether each has configuration. |
| `GET /api/config?scope=&all=true` | The configuration files, each with the folder it belongs to. |
| `GET /api/config?scope=&path=` | One file's text; the `ETag` header is its version. |
| `PUT /api/config?scope=&path=` | Saves a file; `If-Match` with the version refuses the save when the file changed meanwhile. Answers with warnings. |
| `GET /api/config/schema?path=` | The JSON Schema of a file: its keys, their meaning, an example. Drawn as the help beside the editor. |
| `POST /api/config/preview?scope=&path=` | Checks a text without saving it: the refusal or the warnings a save would give. Used while typing. |
| `DELETE /api/config?scope=&path=` | Removes a folder's file. |
| `GET /api/config/effective?scope=` | Where a kind stops inheriting. |

The formats of the configuration files are in [docs/CONFIGURATION.md](../../docs/CONFIGURATION.md).
