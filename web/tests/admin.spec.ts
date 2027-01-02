import { api, expect, get, putConfig, stamp, test } from "./fixtures";

// The plain admin (plugins/admin-ui): a separate app served under /admin/,
// reached from the profile menu. It lists a folder's configuration files per
// kind, its own and the inherited ones, and is a text editor for them.

const proj = `adm-${stamp()}`;

test.beforeAll(async () => {
  await putConfig(proj, "entries/types.json", { types: [{ id: "note", displayName: "Note" }] });
  await putConfig(proj, "entries/enums/color-enum.json", { name: "Color", options: [{ value: "red" }] });
  await putConfig(`${proj}/sub`, "entries/note-fields.json", { fields: [{ id: "body", name: "Body", type: "text" }] });
  await putConfig(`${proj}/cut`, "entries/types.json", { inheritance: "off", types: [{ id: "memo" }] });
});

test("admin: from the profile menu to the folder's configuration files", async ({ page }) => {
  await page.goto(`/folder/${proj}/sub`);
  await page.locator("[data-test=user]").click();
  await page.locator("[data-test=profile-menu] [data-test=ext-link]", { hasText: "Administration" }).click();
  await expect(page).toHaveURL(new RegExp(`/admin/\\?folder=${proj}%2Fsub$`));
  await expect(page.locator("[data-test=folder]")).toHaveText(`/${proj}/sub`);

  // the tree is open down to the folder; folders with configuration are marked
  await expect(page.locator(`.tree [data-folder="${proj}/sub"]`)).toHaveAttribute("aria-current", "page");
  await expect(page.locator(`.tree [data-folder="${proj}"] .mark`)).toHaveAttribute("title", "This folder has configuration of its own");

  // a column per kind, each with its pictogram, and one for the icons
  await expect(page.locator(".column h2")).toHaveText(["Entries", "Documents", "Links", "Comments", "Icons"]);
  await expect(page.locator(".column h2 .kind-icon svg")).toHaveCount(5);
  const entries = page.locator(".column[data-kind=entries]");
  // the folder's own file, and inherited ones in grey, naming where they come from
  await expect(entries.locator('[data-file="entries/note-fields.json"]')).toHaveAttribute("data-status", "own");
  const types = entries.locator('[data-file="entries/types.json"]');
  await expect(types).toHaveAttribute("data-status", "inherited");
  await expect(types.locator(".from")).toHaveText(`from /${proj}`);
  await expect(entries.locator('[data-file="entries/enums/color-enum.json"] .from')).toHaveText(`from /${proj}`);
  await expect(entries.locator(".group .fold")).toHaveText(["Types1", "Fields2", "Enumerations1", "Workflows0"]);
  // a heading folds its files away, and stays folded
  await entries.locator("[data-group=Enumerations] .fold").click();
  await expect(entries.locator('[data-file="entries/enums/color-enum.json"]')).toHaveCount(0);
  await page.reload();
  await expect(entries.locator("[data-group=Enumerations] .fold")).toHaveAttribute("aria-expanded", "false");
  await entries.locator("[data-group=Enumerations] .fold").click();
  await expect(entries.locator('[data-file="entries/enums/color-enum.json"]')).toBeVisible();
  // every kind lists its types.json, defined or not
  await expect(page.locator('.column[data-kind=comments] [data-file="comments/types.json"]')).toBeVisible();

  // a file opens as text, and says whose it is
  await types.click();
  await expect(page).toHaveURL(/file=entries%2Ftypes\.json$/);
  await expect(page.locator("[data-test=about]")).toContainText(`Inherited from /${proj}: /${proj}/sub has no file of its own.`);
  await expect(page.locator("[data-test=text]")).toHaveValue(/"displayName": "Note"/);
  await entries.locator('[data-file="entries/note-fields.json"]').click();
  await expect(page.locator("[data-test=about]")).toHaveText(`A file of /${proj}/sub.`);
  await expect(page.locator("[data-test=text]")).toHaveValue(/"id": "body"/);

  // beside the editor: the keys the file may hold, from the schema the server generates
  const help = page.locator("[data-test=help]");
  await expect(help.locator('[data-key=fields] > summary .required')).toHaveAttribute("title", "Required");
  await help.locator('[data-key=fields] > summary').click();
  await help.locator('[data-key=type] > summary').first().click();
  await expect(help.locator('[data-key=type] .values').first()).toContainText("One line of text.");
  await expect(help.locator("[data-test=example]")).toContainText('"type": "workflow"');
  // the help follows the file, and what a key may hold depends on the kind
  await types.click();
  await expect(help.locator("[data-key=inheritance]")).toContainText("nothing the folders above define for entries applies");
  await help.locator('[data-key=types] > summary').click();
  await expect(help.locator("[data-key=hid]")).toBeVisible();
  await expect(help.locator("[data-key=reverseName]")).toHaveCount(0);
  await expect(help.locator(".form-title")).toHaveText(["A type", "Remove an inherited type"]);
  // it folds away, and stays folded
  await page.locator("[data-test=help-toggle]").click();
  await expect(help.locator(".keys")).toHaveCount(0);
  await page.reload();
  await expect(page.locator("[data-test=help-toggle]")).toHaveAttribute("aria-expanded", "false");
  await page.locator("[data-test=help-toggle]").click();
  await expect(help.locator("[data-key=types]")).toBeVisible();

  // the tree leads to other folders; there the same file is the folder's own
  await page.locator(`.tree [data-folder="${proj}"]`).click();
  await expect(page.locator("[data-test=folder]")).toHaveText(`/${proj}`);
  await expect(page.locator('[data-file="entries/types.json"]')).toHaveAttribute("data-status", "own");
  await expect(page.locator('[data-file="entries/note-fields.json"]')).toHaveCount(0);

  // where inheritance is off, nothing from above is listed
  await page.locator(`.tree [data-folder="${proj}/cut"]`).click();
  const cut = page.locator(".column[data-kind=entries]");
  await expect(cut.locator(".note")).toContainText("Inheritance is off");
  await expect(cut.locator('[data-file="entries/enums/color-enum.json"]')).toHaveCount(0);
  await expect(cut.locator('[data-file="entries/fields.json"]')).toHaveAttribute("data-status", "missing");

  // the browser's history works, and the way back leads to the folder in the main app
  await page.goBack();
  await expect(page.locator("[data-test=folder]")).toHaveText(`/${proj}`);
  await expect(page.locator("[data-test=back]")).toHaveAttribute("href", `/folder/${proj}`);
  await page.locator("[data-test=back]").click();
  await expect(page.locator("corestone-sidebar")).toBeVisible();
});

test("admin: edit, create from the inherited file, add and remove files", async ({ page }) => {
  const dialogs: string[] = [];
  let answer = "";
  page.on("dialog", (d) => { dialogs.push(d.message()); void d.accept(d.type() === "prompt" ? answer : undefined); });
  const folder = `${proj}/edit`;
  await putConfig(folder, "entries/fields.json", { fields: [{ id: "size", name: "Size", type: "integer" }] });
  const stored = async (path: string) => (await fetch(`${api}/config?scope=${encodeURIComponent(folder)}&path=${encodeURIComponent(path)}`)).text();
  await page.goto(`/admin/?folder=${folder}&file=entries/fields.json`);
  const text = page.locator("[data-test=text]");
  const entries = page.locator(".column[data-kind=entries]");
  const opened = (name: string) => expect(page.locator("[data-test=editor] h2")).toHaveText(name);

  // the text is checked as it is typed, before any save: what would be refused, and the warnings
  const verdict = page.locator("[data-test=verdict]");
  await expect(text).toHaveValue(/"id": "size"/);
  await expect(verdict).toHaveText("No problems found.");
  await text.fill('{"fields":[{"id":"size","name":"Size","type":"enum","enum":"sizes"}]}');
  await expect(verdict.locator(".warnings")).toContainText('uses enumeration "sizes", which is not defined');
  await text.fill('{"fields":[');
  await expect(verdict).toContainText("A save would be refused:");
  expect(await stored("entries/fields.json")).not.toContain("sizes"); // nothing was written

  // what the server refuses stays in the editor, with its reason
  await text.fill('{"fields":[{"id":"size","name":"Size","type":"no-such-type"}]}');
  await expect(verdict).toContainText("no-such-type");
  await page.locator("[data-test=save]").click();
  await expect(page.locator("[data-test=save-error]")).toContainText("no-such-type");
  await expect(text).toHaveValue(/no-such-type/);
  // leaving with typed text asks first
  await entries.locator('[data-file="entries/types.json"]').click();
  await opened("entries/types.json");
  expect(dialogs.pop()).toContain("Discard your changes to entries/fields.json?");

  // a valid save is stored in the repository's format, whatever was typed, and warnings are shown
  await entries.locator('[data-file="entries/fields.json"]').click();
  await opened("entries/fields.json");
  await text.fill('{"fields":[{"id":"size","name":"Size","type":"integer"},{"id":"tone","name":"Tone","type":"enum","enum":"tone"}]}');
  await page.keyboard.press("Control+s");
  await expect(page.locator("[data-test=result]")).toContainText("Saved entries/fields.json.");
  await expect(page.locator("[data-test=warnings]")).toContainText("tone");
  expect(await stored("entries/fields.json")).toContain('{\n  "fields": [\n    {\n      "id": "size",\n');
  await expect(text).toHaveValue(/^\{\n  "fields": \[\n/);

  // an inherited file opens as a copy; saving it unchanged creates the folder's own
  const types = entries.locator('[data-file="entries/types.json"]');
  await types.click();
  await opened("entries/types.json");
  await expect(page.locator("[data-test=save]")).toHaveText(`Create in /${folder}`);
  await page.locator("[data-test=save]").click();
  await expect(page.locator("[data-test=result]")).toContainText(`Created entries/types.json in /${folder}.`);
  await expect(types).toHaveAttribute("data-status", "own");
  expect(JSON.parse(await stored("entries/types.json"))).toEqual({ types: [{ id: "note", displayName: "Note" }] });

  // a new file of a group: asked for by id, started with a valid text, created on save
  answer = "tone";
  await entries.locator("[data-group=Enumerations] [data-test=add]").click();
  await opened("entries/enums/tone-enum.json");
  await expect(page.locator("[data-test=about]")).toContainText("Saving creates it here.");
  await text.fill('{"name":"Tone","options":[{"value":"warm"},{"value":"cold"}]}');
  await page.locator("[data-test=save]").click();
  await expect(entries.locator('[data-file="entries/enums/tone-enum.json"]')).toHaveAttribute("data-status", "own");
  await expect(page.locator("[data-test=warnings]")).toHaveCount(0);

  // removing the folder's file brings the inherited one back
  await types.click();
  await opened("entries/types.json");
  await page.locator("[data-test=remove]").click();
  expect(dialogs.pop()).toContain("Remove entries/types.json");
  await expect(page.locator("[data-test=result]")).toContainText("Removed entries/types.json");
  await expect(types).toHaveAttribute("data-status", "inherited");

  // icons: listed with a preview, and written as SVG text
  answer = "dot";
  const icons = page.locator(".column[data-kind=icons]");
  await icons.locator("[data-test=add]").click();
  await opened("icons/dot.svg");
  await expect(text).toHaveValue(/^<svg /);
  // an icon on one line is shown with an element per line
  await page.locator("[data-test=upload]").setInputFiles({ name: "dot.svg", mimeType: "image/svg+xml",
    buffer: Buffer.from('<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16"><g fill="red"><circle cx="8" cy="8" r="6"/></g></svg>') });
  await expect(text).toHaveValue('<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16">\n  <g fill="red">\n    <circle cx="8" cy="8" r="6"/>\n  </g>\n</svg>\n');
  await expect(verdict).toHaveText("No problems found.");
  await page.locator("[data-test=save]").click();
  const dot = icons.locator('[data-file="icons/dot.svg"]');
  await expect(dot).toHaveAttribute("data-status", "own");
  await expect(dot.locator("img.preview")).toHaveJSProperty("naturalWidth", 16);
  expect(await stored("icons/dot.svg")).toContain("<circle");
  // a typo in an icon name shows before saving
  await types.click();
  await opened("entries/types.json");
  await text.fill('{"types":[{"id":"note","presentation":{"icon":"dto"}}]}');
  await expect(verdict.locator(".warnings")).toContainText('type "note" uses icon "dto", which is not defined');
  await text.fill('{"types":[{"id":"note","presentation":{"icon":"dot"}}]}');
  await expect(verdict).toHaveText("No problems found.");
  // the icons are narrowed down by a filter, and long lists scroll inside their column
  answer = "square";
  await icons.locator("[data-test=add]").click();
  expect(dialogs.pop()).toContain("Discard your changes");
  await opened("icons/square.svg");
  await page.locator("[data-test=save]").click();
  await expect(icons.locator('[data-file="icons/square.svg"]')).toBeVisible();
  await icons.locator("[data-test=icon-filter]").fill("squ");
  await expect(icons.locator('[data-file="icons/square.svg"]')).toBeVisible();
  await expect(dot).toBeHidden();
  await icons.locator("[data-test=icon-filter]").fill("");
  await expect(dot).toBeVisible();
  await expect(icons.locator(".body")).toHaveCSS("overflow-y", "auto");
  // the folder got its mark in the tree
  await expect(page.locator(`.tree [data-folder="${folder}"] .mark svg`)).toBeVisible();
  expect((await get<{ folders: { path: string; hasConfig: boolean }[] }>(`/repository/tree?path=${proj}`)).folders.find((f) => f.path === folder)?.hasConfig).toBe(true);
});
