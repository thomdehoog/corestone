// The Corestone API calls this plugin needs. A frontend is served from the
// same origin as Corestone, so the browser sends the signed-in user's session
// cookie with every request; the plugin handles no credentials.

/** A folder of the repository, as the tree lists it. */
export interface Folder {
  name: string;
  path: string; // from the repository root, without a leading "/"; "" is the root
  hasConfig: boolean; // the folder has configuration files of its own
}

/** A configuration file of some folder. */
export interface ConfigFile {
  name: string; // inside the config folder, such as "entries/types.json"
  scope: string; // the folder the file belongs to
  path: string; // in the repository
  etag: string;
  valid: boolean;
  error?: string; // why the server ignores the file
}

/** What is in effect in a folder; this plugin only needs where inheritance stops. */
export interface Analysis {
  /** inheritanceOff: the folder that switched inheritance off for the kind; null when none did. */
  kinds: { kind: string; dir: string; inheritanceOff: string | null }[];
}

export class ApiError extends Error {
  constructor(readonly status: number, message: string) { super(message); }
}

/** What the server says about the folder's configuration after a change: saved, but worth a look. */
export interface Warning { path: string; message: string }

async function request(path: string, init: RequestInit = {}): Promise<Response> {
  const res = await fetch("/api" + path, init);
  if (res.status === 401) {
    // The session ended: the main app is where users sign in.
    window.location.assign("/");
    throw new ApiError(401, "not signed in");
  }
  if (!res.ok) {
    const body = await res.json().catch(() => null) as { error?: string } | null;
    throw new ApiError(res.status, body?.error ?? res.statusText);
  }
  return res;
}

const query = (params: Record<string, string>) => "?" + new URLSearchParams(params).toString();

export const api = {
  /** The folders directly inside a folder. */
  folders: async (path: string): Promise<Folder[]> =>
    ((await (await request("/repository/tree" + query({ path, subtree: "false", limit: "1" }))).json()) as { folders: Folder[] }).folders,

  /** All configuration files the server knows, each with the folder it belongs to (scope). */
  configFiles: async (folder: string): Promise<ConfigFile[]> =>
    ((await (await request("/config" + query({ scope: folder, all: "true" }))).json()) as { files: ConfigFile[] }).files,

  /** One configuration file as text, exactly as stored, with the version (ETag) that was read. */
  configText: async (folder: string, name: string): Promise<{ text: string; etag: string }> => {
    const res = await request("/config" + query({ scope: folder, path: name }));
    return { text: await res.text(), etag: (res.headers.get("ETag") ?? "").replace(/^W\/|"/g, "") };
  },

  /**
   * Writes a file of a folder. The server checks it and refuses what is
   * invalid (ApiError with its message). With an etag the save is refused
   * when somebody else changed the file since it was read.
   */
  save: async (folder: string, name: string, text: string, etag: string | null): Promise<Warning[]> => {
    const res = await request("/config" + query({ scope: folder, path: name }), {
      method: "PUT", body: text, headers: { "Content-Type": "application/json", ...(etag ? { "If-Match": `"${etag}"` } : {}) },
    });
    return ((await res.json()) as { warnings: Warning[] | null }).warnings ?? [];
  },

  /**
   * Checks a text as a file of a folder without saving it. Refused like a
   * save when invalid (ApiError); else the warnings a save would answer.
   */
  check: async (folder: string, name: string, text: string): Promise<Warning[]> => {
    const res = await request("/config/preview" + query({ scope: folder, path: name }), { method: "POST", body: text, headers: { "Content-Type": "application/json" } });
    return ((await res.json()) as { warnings: Warning[] | null }).warnings ?? [];
  },

  /** The JSON Schema of a configuration file: its keys with their meaning, and an example. */
  schema: async (name: string): Promise<unknown> => (await request("/config/schema" + query({ path: name }))).json(),

  /** Removes a folder's file; what the folders above define applies again. */
  remove: async (folder: string, name: string, etag: string): Promise<Warning[]> => {
    const res = await request("/config" + query({ scope: folder, path: name }), { method: "DELETE", headers: { "If-Match": `"${etag}"` } });
    return ((await res.json()) as { warnings: Warning[] | null }).warnings ?? [];
  },

  /** The address of an icon file, for an <img>. */
  iconAddress: (folder: string, name: string, etag: string) => "/api/config" + query({ scope: folder, path: name, v: etag }),

  analysis: async (folder: string): Promise<Analysis> =>
    (await (await request("/config/effective" + query({ scope: folder }))).json()) as Analysis,
};
