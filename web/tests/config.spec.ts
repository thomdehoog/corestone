import { addType, defineTypes, expect, get, post, putConfig, seedDomain, stamp, test } from "./fixtures";
test("type icons support backgrounds and color-only markers", async ({ page }) => {
  await page.goto("/");
  await page.evaluate(async () => {
    await customElements.whenDefined("corestone-type-icon");
    for (const [id, presentation] of Object.entries({
      color: { backgroundColor: "rebeccapurple" },
      image: { icon: "testcase", backgroundColor: "rgb(10, 20, 30)" },
      fallback: {},
    })) {
      const element = document.createElement("corestone-type-icon");
      Object.assign(element, { id: `marker-${id}`, kind: "entry", schema: { type: "test", displayName: "Test", presentation } });
      document.body.append(element);
    }
  });
  const color = page.locator("#marker-color .type-icon");
  await expect(color).toHaveCSS("background-color", "rgb(102, 51, 153)");
  await expect(color).toHaveCSS("width", "16px");
  await expect(color).toHaveCSS("height", "16px");
  await expect(page.locator("#marker-color .kind-icon")).toHaveCount(0);
  await expect(page.locator("#marker-image .type-icon")).toHaveCSS("background-color", "rgb(10, 20, 30)");
  await expect(page.locator("#marker-fallback .kind-icon")).toBeVisible();
});


// The client follows the configuration (docs/CONFIGURATION.md): it offers
// only the kinds with types in a folder, shows stored fields the type no
// longer defines read-only, and suggests the values in use for extendable
// enumerations.

const id = stamp();
const folder = `cfg-${id}`;
const quiet = `${folder}/quiet`;

test.beforeAll(async () => {
  await seedDomain(folder, "C" + id.slice(-3).toUpperCase());
  await addType(folder, "entries", { id: "note", displayName: "Note",
    fields: [{ id: "topic", name: "Topic", type: "enum", extendable: true, options: [{ value: "known" }] }] });
  // A subfolder with entry types only: no documents, links or comments there.
  for (const kind of ["documents", "links", "comments"] as const) await defineTypes(quiet, kind, [], { inheritance: "off" });
});

test("only kinds with types are offered, and comments need a comment type", async ({ page }) => {
  await page.goto(`/folder/${folder}`);
  await page.locator("button", { hasText: "＋ New" }).click();
  await expect(page.locator("[data-test=new-comment]")).toBeVisible();
  await expect(page.locator("[data-test=new-document]")).toBeVisible();

  const q = await post("/entries", { path: quiet, type: "req", title: `Quiet ${id}`, fields: { priority: "low" } });
  await page.goto(`/folder/${quiet}`);
  await page.locator("button", { hasText: "＋ New" }).click();
  await expect(page.locator("[data-test=new-entry]")).toBeVisible();
  for (const k of ["document", "link", "comment"]) await expect(page.locator(`[data-test=new-${k}]`)).toHaveCount(0);

  await page.goto(`/artifact/${q.meta.guid}`);
  await expect(page.locator("[data-test=no-comment-type]")).toBeVisible();
  await expect(page.locator("[data-test=comment-text]")).toHaveCount(0);
  await expect(page.locator("[data-test=no-link-types]")).toBeVisible();
});

test("a field the type no longer defines is read-only and can be removed", async ({ page }) => {
  const e = await post("/entries", { path: folder, type: "req", title: `Legacy ${id}`, fields: { priority: "low", effort: 5 } });
  // effort is dropped from the type: the stored value stays
  await putConfig(folder, "entries/req-fields.json", { fields: [
    { id: "priority", name: "Priority", type: "enum", required: true, options: [{ value: "low" }, { value: "high" }] },
    { id: "rationale", name: "Rationale", type: "multiline" }] });
  await page.goto(`/artifact/${e.meta.guid}`);
  const field = page.locator("#sec-fields [data-field=effort]");
  await expect(field.locator(".undeclared")).toContainText("not defined for this type");
  await expect(field.locator("input")).toBeDisabled();
  await expect(field.locator("input")).toHaveValue("5");
  await field.locator("[data-test=remove-field]").click();
  await page.locator("[data-test=save]").click();
  await expect(page.locator(".toast.success", { hasText: "Saved" })).toBeVisible();
  await expect(page.locator("#sec-fields [data-field=effort]")).toHaveCount(0);
  const stored = await get<{ data: { fields: Record<string, unknown> } }>(`/entries/${e.meta.guid}`);
  expect(stored.data.fields.effort).toBeUndefined();
});

test("extendable enumerations suggest the values in use", async ({ page }) => {
  await post("/entries", { path: folder, type: "note", title: `Custom topic ${id}`, fields: { topic: `custom-${id}` } });
  const other = await post("/entries", { path: folder, type: "note", title: `Other note ${id}` });
  await page.goto(`/artifact/${other.meta.guid}`);
  const field = page.locator("#sec-fields [data-field=topic]");
  await field.locator(".enum-trigger").click();
  await expect(field.locator('.enum-option[data-value="known"]')).toBeVisible();
  await expect(field.locator(`.enum-option[data-value="custom-${id}"]`)).toBeVisible();
});

test("a configured default folder is pre-selected when creating", async ({ page }) => {
  // proj is a project of its own; its default folder is relative to the
  // project, also when the artifact is created further down.
  const proj = `${folder}/proj`;
  await putConfig(proj, "entries/types.json", { defaultFolder: "items", types: [
    { id: "story", displayName: "Story" },
    { id: "defect", displayName: "Defect", defaultFolder: `/${proj}/triage/new` }] });
  await page.goto(`/folder/${proj}/deep`);
  await page.locator("[data-test=new]").click();
  await page.locator("[data-test=new-entry]").click();
  await page.locator(".type-card[data-type=story]").click();
  await expect(page.locator("#new-path")).toHaveValue(`${proj}/items`);
  await page.locator("#new-title").fill(`Story ${id}`);
  await page.locator("[data-test=create]").click();
  await expect(page).toHaveURL(new RegExp(`folder=${encodeURIComponent(proj + "/items")}`));

  // A type's own setting wins, and a leading "/" counts from the repository root.
  await page.goto(`/folder/${proj}/deep`);
  await page.locator("[data-test=new]").click();
  await page.locator("[data-test=new-entry]").click();
  await page.locator(".type-card[data-type=defect]").click();
  await expect(page.locator("#new-path")).toHaveValue(`${proj}/triage/new`);
  // It is a default only: another folder can be chosen and is kept.
  await page.locator("#new-path").fill(`${proj}/elsewhere`);
  await page.locator("#new-title").fill(`Defect ${id}`);
  await page.locator("[data-test=create]").click();
  await expect(page).toHaveURL(new RegExp(`folder=${encodeURIComponent(proj + "/elsewhere")}`));

  // Without a setting the artifact is saved where it is created.
  await page.goto(`/folder/${folder}`);
  await page.locator("[data-test=new]").click();
  await page.locator("[data-test=new-entry]").click();
  await page.locator(".type-card[data-type=note]").click();
  await expect(page.locator("#new-path")).toHaveValue(folder);
});

test("new link and comment: required fields above the built-in ones, the others below", async ({ page }) => {
  const proj = `${folder}/order`;
  await putConfig(proj, "links/types.json", { types: [{ id: "traces", displayName: "traces" }] });
  await putConfig(proj, "links/traces-fields.json", { fields: [
    { id: "note", name: "Note", type: "text" },
    { id: "reason", name: "Reason", type: "text", required: true },
    { id: "weight", name: "Weight", type: "integer", required: true },
    { id: "extra", name: "Extra", type: "text" }] });
  await putConfig(proj, "comments/types.json", { types: [{ id: "remark", displayName: "Remark" }] });
  await putConfig(proj, "comments/fields.json", { fields: [
    { id: "audience", name: "Audience", type: "text" },
    { id: "topic", name: "Topic", type: "text", required: true }] });
  // the labels of the form, top to bottom (without the mark of a required field)
  const labels = async () => (await page.locator(".dialog form .field > label").allTextContents()).map((t) => t.replace("*", "").trim());
  await page.goto(`/folder/${proj}`);
  await page.locator("[data-test=new]").click();
  await page.locator("[data-test=new-link]").click();
  await page.locator(".type-card[data-type=traces]").click();
  expect(await labels()).toEqual(["Reason", "Weight", "Source", "Target", "Note", "Extra"]);
  await page.keyboard.press("Escape");
  await page.locator("[data-test=new]").click();
  await page.locator("[data-test=new-comment]").click();
  await page.locator(".type-card[data-type=remark]").click();
  expect(await labels()).toEqual(["Topic", "On", "Text", "Audience"]);
});
