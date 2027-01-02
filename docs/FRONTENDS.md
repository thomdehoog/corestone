# Frontends — separate apps next to the main app

Corestone can serve further single-page apps from the same process — an administration app, a
special view — and link to them from the main app, without loading their code into the main app.
They are declared in a definition file that only the server operator controls.

> Status: the definition file, serving by role, the link list and the links in the main app are
> implemented. A frontend uses the signed-in user's session; its `permissions` and `apiScopes`
> are checked for validity only and do not limit its API calls yet.

The repository ships one, the plain admin, with a walkthrough for writing your own:
[plugins/README.md](../plugins/README.md).

## 1. The definition file

Given at start: `-frontends /etc/corestone/frontends.json` (or `CORESTONE_FRONTENDS`).

```json
{
  "frontends": [
    {
      "id": "risk-view",
      "dir": "/opt/corestone/frontends/risk-view",
      "mount": "/views/risk/",
      "spa": true,
      "role": "user",
      "permissions": ["entries:r", "links:r", "config.entries:r"],
      "scopes": ["/projects/safety"],
      "excludedScopes": ["/projects/safety/archive"],
      "apiScopes": ["/projects/safety"],
      "links": [
        { "target": "cs-ext-views", "label": "Risk matrix", "icon": "risk",
          "href": "/views/risk/?{context}", "order": 10 }
      ]
    }
  ]
}
```

| Key | Meaning |
|---|---|
| `id` | Unique name of the frontend. |
| `dir` | Folder with the built static files; a relative path counts from the definition file. |
| `mount` | URL path the files are served under. |
| `spa` | Paths below `mount` that are no file answer with its `index.html`. |
| `role` | Who sees the links and may load the files: `user` or `admin`. |
| `permissions` | What the frontend may do through the API (names below). |
| `scopes` | Repository folders where the links appear. Absent: everywhere. |
| `excludedScopes` | Folders where the links never appear; always wins over `scopes`. |
| `apiScopes` | Repository folders the frontend may reach through the API. Absent: unlimited. |
| `links` | Navigation points in the main app; a frontend may have several. |
| `links[].target` | Id of the element in the main app the link is drawn into. |
| `links[].label`, `icon` | What the main app draws. Never HTML from the frontend. `icon` is the name of a repository icon (`icons/<name>.svg` in the configuration), looked up from the current folder like a type's icon; a name no folder defines shows no icon. |
| `links[].href` | Where the link leads: into the frontend's mount, with placeholders. |
| `links[].order` | Position among the links of a target; ties by `id`. |

**Scopes** are paths from the repository root (`/` is the whole repository) and cover the folder
and everything below it. A frontend is active in a folder that is inside at least one scope and
inside no excluded scope; a scope inside an excluded scope stays inactive.

**Permission names** are `<area>:<right>` with the areas `entries`, `documents`, `links`,
`comments`, `config.entries`, `config.documents`, `config.links`, `config.comments`, `users` and
`auth`, and the rights `r` (read), `w` (create and change) and `d` (delete). `auth` has no `d`.

## 2. What the server checks

A file that breaks one of these rules is refused as a whole:

- `id` and `mount` are unique; mounts do not overlap.
- A mount is not the root and not below a path Corestone serves itself (`/api/`, `/drawio/`,
  `/chunks/`, `/folder/`, `/artifact/`).
- `role` is `user` or `admin`; every permission name is known; unknown keys are refused.
- A link's `href` leads into its frontend's mount.

Logged as a warning, since it may be right later: a folder without `index.html`, and links that
appear in folders outside the frontend's `apiScopes`.

## 3. Changes without a restart

The server watches the file. A valid change takes effect within seconds: new mounts are served,
removed ones stop being served at once. An invalid file is rejected and logged, and the last
valid definition stays in effect. At start, a named file that is missing or invalid stops the
server.

## 4. Who gets what

- `GET /api/frontends` lists the links of the frontends the signed-in user may use, ordered by
  target, `order` and frontend id, each with its `scopes` and `excludedScopes` (as folder paths
  without the leading `/`; empty is the root). The main app fetches it again after a reload.
- The files of a frontend are served only to users with its role. Without a session the browser
  is sent to the main app to sign in; a signed-in user without the role gets 403.
- Without sign-in (`-auth none`, for testing only) everybody counts as administrator.

## 5. Where the main app shows the links

| Target | Place |
|---|---|
| `cs-ext-admin` | The profile menu (the button with the user's name in the header), after the user's own items. |
| `cs-ext-views` | The sidebar, between the folders and the types. |

A link appears only while the current folder is inside the frontend's scopes; a place without
links takes no room. A link whose target the main app does not have is left out, with a warning
in the browser console. The app fetches the list when it loads and when its connection to the
server comes back.

Placeholders in `href` are filled in from the current view, URL-encoded:

| Placeholder | Becomes |
|---|---|
| `{folder}` | The current folder, as a path without the leading `/`; empty at the root. |
| `{guid}` | The open artifact; empty when none is open. |
| `{context}` | A query string of all that is known: `folder`, `guid`, `kind`, `type`, without the keys that have no value. |

## 6. Trust

Frontends are served from the same origin as Corestone, and only the operator adds them. A
frontend's JavaScript therefore runs with the signed-in user's session in the browser; install
only frontends you trust.
