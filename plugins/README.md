# Plugins

A **frontend plugin** is a separate web app that Corestone serves next to the main app and links
from it: an administration app, a special view. It is a folder of static files. It runs in the
browser with the signed-in user's session and does everything through the public API, so it can
do nothing the API does not allow that user.

| Here | What |
|---|---|
| `frontends.json` | The definition file: which plugins Corestone serves, where, for whom, and the links the main app shows. |
| `admin-ui/` | The plain admin: a text editor for the configuration files of a folder. Also the example to copy. |

The format of `frontends.json` and the server's rules are in [docs/FRONTENDS.md](../docs/FRONTENDS.md).

## Run Corestone with the plugins

```sh
make build        # builds the main app, the plugins and the server
./bin/corestone -repo data/corestone.git -db "$CORESTONE_DB" -web web/dist -frontends plugins/frontends.json
```

`make run` does the same. An admin then finds **Administration** in the profile menu (the button
with the user's name).

## Write your own

1. **Copy `admin-ui/`** to a folder of your own, here or anywhere on the server's disk. Nothing
   in it refers to the rest of this repository.
2. **Build it** (`npm install && npm run build`). The result is `dist/`: an `index.html` and what
   it loads. Any tool that produces static files works; a hand-written `index.html` does too.
3. **Declare it** in `frontends.json`:

   ```json
   {
     "id": "my-view",
     "dir": "my-view/dist",
     "mount": "/views/mine/",
     "spa": true,
     "role": "user",
     "scopes": ["/projects/safety"],
     "links": [
       { "target": "cs-ext-views", "label": "My view", "href": "/views/mine/?{context}", "order": 10 }
     ]
   }
   ```

   The running server picks the change up within seconds. A mistake in the file is logged and
   the last valid definition stays in effect.
4. **Open it** from the main app: the link appears in the sidebar (`cs-ext-views`) or the profile
   menu (`cs-ext-admin`), in the folders of its scopes.

## Rules of thumb

- **Use relative addresses** for your own files (`main.js`, not `/main.js`), so that the app
  works under any mount.
- **Call the API at `/api/...`.** The browser sends the session cookie by itself. On `401` send
  the user to `/` to sign in.
- **Read where you are from the address.** The main app fills `{folder}`, `{guid}` or `{context}`
  into your link.
- **Insert text as text, never as HTML.** Names, titles and field values come from the repository.
- **No inline scripts.** Corestone's content security policy allows scripts from files only.
