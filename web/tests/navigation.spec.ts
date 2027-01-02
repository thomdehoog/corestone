import { answerPrompt, api, expect, get, post, seedDomain, stamp, test } from "./fixtures";
import type { Page } from "@playwright/test";

// Navigation and shell behaviour: keyboard shortcuts, breadcrumbs,
// history navigation, deep links, filters, the kind menu, columns, sorting,
// collapse state, responsive layout, dark mode, status and reindex.

const id = stamp();
const folder = `nav-${id}`;
const guids: Record<string, string> = {};

test.beforeAll(async () => {
  await seedDomain(folder, "N" + id.slice(-3).toUpperCase());
  const a = await post("/entries", { path: `${folder}/alpha`, type: "req", title: `Alpha one ${id}`, fields: { priority: "high", effort: 1 } });
  const b = await post("/entries", { path: `${folder}/beta`, type: "req", title: `Beta two ${id}`, fields: { priority: "low", effort: 2 } });
  const t = await post("/entries", { path: `${folder}/alpha`, type: "tc", title: `Gamma test ${id}` });
  const d = await post("/documents", { path: `${folder}/beta`, type: "spec", title: `Delta doc ${id}` });
  await post("/links", { type: "verifies", source: t.meta.guid, target: a.meta.guid });
  await post("/comments", { subject: a.meta.guid, text: "note", author: "nav" });
  Object.assign(guids, { a: a.meta.guid, b: b.meta.guid, t: t.meta.guid, d: d.meta.guid });
});

test("keyboard shortcuts, breadcrumbs and browser history", async ({ page }) => {
  await page.goto(`/folder/${folder}`);
  await page.keyboard.press("/");
  await expect(page.locator("[data-test=search]")).toBeFocused();
  await page.keyboard.press("Escape");
  await page.locator("body").click({ position: { x: 700, y: 700 } });
  await page.keyboard.press("n");
  await expect(page.locator(".dialog")).toContainText("What do you want to create");
  await page.keyboard.press("Escape");
  await expect(page.locator(".dialog")).toHaveCount(0);
  // breadcrumbs
  await page.locator(`.tree .row[data-folder="${folder}/alpha"]`).click();
  await expect(page.locator("header .crumbs")).toContainText("alpha");
  await page.locator("header .crumbs a", { hasText: folder }).click();
  await expect(page.locator("header .crumbs")).toContainText(folder);
  // open an artifact, Escape closes it, back reopens it
  await page.locator(`.tree .row[data-folder="${folder}/alpha"]`).click();
  await page.locator("corestone-overview table.grid tbody tr", { hasText: `Alpha one ${id}` }).click();
  await expect(page.locator("corestone-detail [data-test=title]")).toHaveValue(`Alpha one ${id}`);
  await page.locator(".toolbar .hint").click(); // out of the title field, not into the query field
  await page.keyboard.press("Escape");
  await expect(page.locator("corestone-detail")).toHaveCount(0);
  await page.goBack();
  await expect(page.locator("corestone-detail [data-test=title]")).toHaveValue(`Alpha one ${id}`);
  await page.goBack();
  await expect(page.locator("corestone-detail")).toHaveCount(0);
  await page.goForward();
  await expect(page.locator("corestone-detail [data-test=title]")).toHaveValue(`Alpha one ${id}`);
  // the header brand goes home
  await page.locator("header .brand").click();
  await expect(page.locator("header .crumbs")).toContainText("Repository");
});

test("deep links: section tab, expanded layout, folder context", async ({ page }) => {
  await page.goto(`/artifact/${guids.a}?tab=history&max=artifact`);
  await expect(page.locator(".quicklinks a.active")).toHaveText(/History/);
  await expect(page.locator("corestone-overview")).toBeHidden();
  await expect(page.locator(".tree .row.selected")).toContainText("alpha"); // folder inferred from the artifact
  await page.locator(".detail-head button[title='Restore layout']").click();
  await expect(page.locator("corestone-overview")).toBeVisible();
  await expect(page).not.toHaveURL(/max=/);
  await page.locator(".quicklinks a", { hasText: "Comments" }).click();
  await expect(page).toHaveURL(/tab=comments/);
  await expect(page.locator("#sec-comments .comment")).toHaveCount(1);
  // Escape closes it and drops the tab from the URL
  await page.locator(".quicklinks a", { hasText: "Comments" }).blur();
  await page.keyboard.press("Escape");
  await expect(page).not.toHaveURL(/tab=/);
});

test("overview: kind menu, schema columns, subtree, sorting stability, social counts", async ({ page }) => {
  await page.goto(`/folder/${folder}?subtree=1`);
  const table = page.locator("corestone-overview table.grid");
  await expect(table.locator("thead")).toContainText("Priority");
  await expect(table.locator("thead")).toContainText("Effort");
  await expect(table.locator("tbody tr")).toHaveCount(4);
  const alpha = table.locator("tbody tr", { hasText: `Alpha one ${id}` });
  await expect(alpha).toContainText("high");
  await expect(alpha.locator(".link-count")).toHaveText("⇄ 1");
  await expect(alpha.locator(".comment-count")).toHaveText("✎ 1");
  // what is shown: one button with the icon of the active view, which opens a menu of all of them
  const kind = page.locator("[data-test=kind]");
  const menu = page.locator("[data-test=kind-menu]");
  const show = async (k: string) => { await kind.click(); await menu.locator(`[data-test=kind-${k}]`).click(); await expect(menu).toBeHidden(); await expect(kind).toHaveAttribute("data-kind", k); };
  await expect(kind.locator(".kind-icon")).toHaveClass([/entry/, /document/]);
  await kind.click();
  await expect(menu.locator(".mi")).toHaveText(["Entries + Docs", "Entries", "Documents", "Links", "Comments"]);
  await expect(menu.locator("[data-test=kind-all] .kind-icon svg")).toHaveCount(2); // each with its pictogram
  await expect(menu.locator("[data-test=kind-link] .kind-icon.link svg")).toBeVisible();
  await expect(menu.locator(".mi[aria-checked=true]")).toHaveText("Entries + Docs");
  await kind.click(); // a second click closes it
  await expect(menu).toBeHidden();
  await show("document");
  await expect(kind.locator(".kind-icon")).toHaveClass([/document/]);
  await expect(kind).toHaveAttribute("title", "Showing: Documents");
  await expect(table.locator("tbody tr")).toHaveCount(1);
  await expect(table.locator("tbody tr .kind-icon.document")).toBeVisible();
  await show("link");
  await expect(table.locator("tbody tr")).toHaveCount(1);
  await expect(table.locator("tbody tr")).toContainText("verifies");
  await show("comment");
  await expect(table.locator("tbody tr")).toHaveCount(1);
  // with the keyboard: ↓ opens it on the active view, the arrow keys move, Escape gives the focus back
  await kind.focus();
  await page.keyboard.press("ArrowDown");
  await expect(menu.locator("[data-test=kind-comment]")).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(menu).toBeHidden();
  await expect(kind).toBeFocused();
  await page.keyboard.press("Enter");
  await page.keyboard.press("ArrowDown"); // round to the first
  await expect(menu.locator("[data-test=kind-all]")).toBeFocused();
  await page.keyboard.press("Enter");
  await expect(kind).toHaveAttribute("data-kind", "all");
  await expect(table.locator("tbody tr")).toHaveCount(4);
  await page.locator("[data-test=subtree]").uncheck();
  await expect(page.locator("corestone-overview .empty-state")).toContainText("Nothing here yet");
  // by-type counts in the sidebar reflect the subtree
  await expect(page.locator(".tree .row[data-type=req] .count")).toHaveText("2");
  await page.locator(".tree .row[data-type=tc]").click();
  await expect(page.locator("[data-test=subtree]")).not.toBeChecked();
  await expect(page).not.toHaveURL(/subtree=1/);
  await expect(page.locator("corestone-overview .empty-state")).toContainText("Nothing here yet");
  await page.locator("[data-test=subtree]").check();
  await expect(table.locator("tbody tr")).toHaveCount(1);
  await expect(page.locator(".toolbar .hint")).toContainText("Test case");
  await page.locator(".tree .row[data-type=req]").click();
  await expect(page.locator("[data-test=subtree]")).toBeChecked();
  await expect(table.locator("tbody tr")).toHaveCount(2);
  await page.locator(`.tree .row[data-folder="${folder}/alpha"]`).click();
  await expect(page.locator("[data-test=subtree]")).toBeChecked();
  await expect(table.locator("tbody tr")).toHaveCount(2);
});

test("search: text, HID, results across folders, clearing", async ({ page }) => {
  await page.goto(`/folder/${folder}`);
  await page.locator("[data-test=search]").fill("gamma");
  await expect(page).toHaveURL(/q=gamma/);
  await expect(page.locator("[data-test=subtree]")).not.toBeChecked();
  await expect(page.locator("corestone-overview .empty-state")).toContainText("Nothing here yet");
  await page.locator("[data-test=subtree]").check();
  await expect(page).toHaveURL(/q=gamma/);
  await expect(page.locator("corestone-overview table.grid tbody tr")).toHaveCount(1);
  const hid = (await (await fetch(`${api}/entries/${guids.b}`)).json()).meta.hid as string;
  await page.locator("[data-test=search]").fill(hid);
  await expect(page.locator("corestone-overview table.grid tbody tr", { hasText: `Beta two ${id}` })).toHaveCount(1);
  // the field takes a query: fields by name, combined
  await page.locator("[data-test=search]").fill(`title:beta AND NOT title:gamma`);
  await expect(page.locator("corestone-overview table.grid tbody tr")).toHaveCount(1);
  await expect(page.locator("corestone-overview table.grid tbody tr", { hasText: `Beta two ${id}` })).toHaveCount(1);
  // a half-typed query leaves the table as it is and says what is wrong
  await page.locator("[data-test=search]").fill(`title:beta AND (`);
  await expect(page.locator("[data-test=query-error]")).toContainText("position");
  await expect(page.locator("corestone-overview table.grid tbody tr")).toHaveCount(1);
  // what cannot match gives a note, and the rest of the query still runs
  await page.locator("[data-test=search]").fill(`title:beta OR nosuchfield:1`);
  await expect(page.locator("[data-test=query-error]")).toHaveCount(0);
  await expect(page.locator("[data-test=query-warning]")).toContainText("nosuchfield");
  await expect(page.locator("corestone-overview table.grid tbody tr")).toHaveCount(1);
  await page.locator("[data-test=search]").fill("");
  await expect(page.locator("[data-test=query-warning]")).toHaveCount(0);
  await expect(page.locator("header .crumbs")).toContainText(folder);
  await expect(page).not.toHaveURL(/q=/);
});

test("navigation collapse persists; responsive layout; dark mode", async ({ page, browser }) => {
  await page.goto(`/folder/${folder}`);
  await page.locator("header button[title='Toggle navigation']").click();
  await expect(page.locator("corestone-sidebar")).toBeHidden();
  await page.reload();
  await expect(page.locator("corestone-sidebar")).toBeHidden();
  await page.locator("header button[title='Toggle navigation']").click();
  await expect(page.locator("corestone-sidebar")).toBeVisible();
  // phone-sized viewport: no horizontal overflow, table still usable
  await page.goto(`/folder/${folder}/alpha`);
  await page.setViewportSize({ width: 800, height: 900 });
  await expect(page.locator("corestone-sidebar")).toBeVisible(); // overlays the content on small screens
  await page.locator(".nav-scrim").click({ position: { x: 700, y: 400 } }); // tapping beside the overlay closes it
  await expect(page.locator("corestone-sidebar")).toBeHidden();
  await page.locator("corestone-overview table.grid tbody tr").first().click();
  await expect(page.locator("corestone-detail [data-test=title]")).toBeVisible();
  const overflow = await page.evaluate(() => document.querySelector(".shell")!.scrollWidth - document.querySelector(".shell")!.clientWidth);
  expect(overflow).toBe(0);
  // a first visit on a phone starts with the navigation closed; choosing a folder closes it again
  const phone = await browser.newContext({ viewport: { width: 420, height: 860 } });
  const small = await phone.newPage();
  await small.goto(`/folder/${folder}?subtree=1`);
  await expect(small.locator("corestone-sidebar")).toBeHidden();
  await expect(small.locator("corestone-overview table.grid tbody tr").first()).toBeVisible();
  await small.locator("header button[title='Toggle navigation']").click();
  await expect(small.locator("corestone-sidebar")).toBeVisible();
  await small.locator(`.tree .row[data-folder='${folder}/alpha']`).click();
  await expect(small.locator("corestone-sidebar")).toBeHidden();
  await expect(small).toHaveURL(new RegExp(`/folder/${folder}/alpha`));
  await small.locator("corestone-overview table.grid tbody tr").first().click();
  await expect(small.locator("corestone-detail [data-test=title]")).toBeVisible();
  await phone.close();
  // dark mode renders with dark background and readable text
  const ctx = await browser.newContext({ colorScheme: "dark", viewport: { width: 1200, height: 800 } });
  const dark = await ctx.newPage();
  await dark.goto(`/artifact/${guids.a}`);
  await expect(dark.locator("corestone-detail [data-test=title]")).toHaveValue(`Alpha one ${id}`);
  const bg = await dark.evaluate(() => getComputedStyle(document.body).backgroundColor);
  expect(bg).toMatch(/rgb\((\d+), (\d+), (\d+)\)/);
  const [r, g, b] = bg.match(/\d+/g)!.map(Number);
  expect(r + g + b).toBeLessThan(200);
  await ctx.close();
});

test("theme choice in the name dialog: preview, cancel, persist", async ({ page }) => {
  await page.emulateMedia({ colorScheme: "light" });
  await page.goto(`/folder/${folder}`);
  const bgSum = async () => (await page.evaluate(() => getComputedStyle(document.body).backgroundColor)).match(/\d+/g)!.slice(0, 3).map(Number).reduce((a, b) => a + b, 0);
  const theme = () => page.evaluate(() => document.documentElement.dataset.theme ?? "auto");
  // the user button opens the profile menu; its first item is the name and theme dialog
  const userButton = page.locator("[data-test=user]");
  const user = { click: async () => { await userButton.click(); await page.locator("[data-test=profile-account]").click(); } };
  expect(await bgSum()).toBeGreaterThan(600);
  // choosing previews right away; Cancel restores the previous theme
  await user.click();
  await expect(page.locator(".dialog [data-theme-choice=auto]")).toHaveAttribute("aria-checked", "true");
  await page.locator(".dialog [data-theme-choice=dark]").click();
  expect(await theme()).toBe("dark");
  expect(await bgSum()).toBeLessThan(200);
  await page.locator(".dialog [data-test=dialog-close]").click();
  expect(await theme()).toBe("auto");
  expect(await bgSum()).toBeGreaterThan(600);
  // Save keeps it, across reloads
  await user.click();
  await page.locator(".dialog [data-theme-choice=dark]").click();
  await page.locator(".dialog button[type=submit]").click();
  await page.reload();
  await expect(userButton).toBeVisible();
  expect(await theme()).toBe("dark");
  expect(await bgSum()).toBeLessThan(200);
  // a forced light theme wins over a dark system; Auto follows the system again
  await page.emulateMedia({ colorScheme: "dark" });
  await user.click();
  await page.locator(".dialog [data-theme-choice=light]").click();
  expect(await bgSum()).toBeGreaterThan(600);
  await page.locator(".dialog [data-theme-choice=auto]").click();
  expect(await bgSum()).toBeLessThan(200);
  await page.locator(".dialog button[type=submit]").click();
  await page.reload();
  await expect(userButton).toBeVisible();
  expect(await theme()).toBe("auto");
});

test("invalid configuration files are announced and can be dismissed", async ({ page }) => {
  const issue = { severity: "error", code: "invalid-config", path: `${folder}/.corestone/config/entries/types.json`, message: "validation failed: schema is not valid JSON: invalid character" };
  await page.route("**/api/repository", async (route) => {
    const res = await route.fetch();
    await route.fulfill({ response: res, json: { ...(await res.json()), invalidConfig: [issue] } });
  });
  await page.goto(`/folder/${folder}`);
  const banner = page.locator("[data-test=config-warnings]");
  await expect(banner).toContainText("A configuration problem");
  await expect(banner).toContainText(issue.path);
  await expect(banner).toContainText("not valid JSON");
  await expect(banner).toContainText("this file is ignored");
  await banner.getByRole("button", { name: "Dismiss" }).click();
  await expect(banner).toHaveCount(0);
});

test("status indicator, user name and reindex", async ({ page }) => {
  await page.goto(`/folder/${folder}`);
  await expect(page.locator("header .status")).toContainText("in sync", { timeout: 20000 });
  await page.locator("[data-test=user]").click();
  await page.locator("[data-test=profile-account]").click();
  await answerPrompt(page, "Zoë");
  await expect(page.locator("[data-test=user]")).toHaveText("Zoë");
  await page.reload();
  await expect(page.locator("[data-test=user]")).toHaveText("Zoë");
  const before = (await get<{ projection: { lastRebuild?: string } }>("/repository")).projection.lastRebuild ?? "";
  await page.locator("header button", { hasText: "Reindex" }).click();
  await expect(page.locator(".toast", { hasText: "Reindex started" })).toBeVisible();
  // wait for the rebuild itself to finish, not just for the header to look calm
  await expect.poll(async () => (await get<{ projection: { lastRebuild?: string } }>("/repository")).projection.lastRebuild ?? "", { timeout: 60000 }).not.toBe(before);
  await expect(page.locator("header .status")).toContainText("in sync", { timeout: 20000 });
  await expect(page.locator("corestone-overview table.grid tbody tr, .empty-state").first()).toBeVisible();
  // a large folder still lists and filters quickly
  const many = Array.from({ length: 120 }, (_, i) => post("/entries", { path: `${folder}/bulk`, type: "req", title: `Bulk ${i} ${id}`, fields: { priority: "low", effort: i } }));
  await Promise.all(many);
  await page.locator(`.tree .row[data-folder="${folder}/bulk"]`).click();
  await expect(page.locator(".toolbar .hint")).toContainText("120 entries and docs");
  // rows are loaded lazily: the table knows all of them but renders the visible ones
  await expect(page.locator("corestone-overview table.grid")).toHaveAttribute("aria-rowcount", "120");
  expect(await page.locator("corestone-overview table.grid tbody tr").count()).toBeLessThan(120);
  await page.locator("[data-test=search]").fill(`Bulk 7 ${id}`);
  await expect(page.locator("corestone-overview table.grid tbody tr")).toHaveCount(1);
  await expect(page.locator("corestone-overview table.grid")).toHaveAttribute("aria-rowcount", "1");
});

test("the divider between overview and detail can be dragged, keyed, reset, and is remembered", async ({ page }) => {
  await page.goto(`/folder/${folder}/alpha`);
  const overview = page.locator("corestone-overview");
  const bar = page.locator("[data-test=splitter]");
  const height = async () => (await overview.boundingBox())!.height;
  const initial = await height();
  const box = (await bar.boundingBox())!;
  await page.mouse.move(box.x + box.width / 2, box.y + 3);
  await page.mouse.down();
  await page.mouse.move(box.x + box.width / 2, box.y + 153, { steps: 5 });
  await page.mouse.up();
  expect(await height()).toBeGreaterThan(initial + 120);
  const dragged = await height();
  await page.reload();
  await expect.poll(height).toBeCloseTo(dragged, -1);
  await bar.focus();
  await page.keyboard.press("ArrowUp");
  expect(await height()).toBeLessThan(dragged);
  await bar.dblclick();
  await expect.poll(height).toBeCloseTo(initial, -1);
  // hidden when the detail view is expanded
  await page.goto(`/artifact/${guids.a}?max=artifact`);
  await expect(page.locator("corestone-detail [data-test=title]")).toHaveValue(`Alpha one ${id}`);
  await expect(bar).toBeHidden();
  expect((await page.locator("corestone-detail").boundingBox())!.height).toBeGreaterThan(300);
});

test("the folder navigation edge can be dragged, keyed, reset, and is remembered", async ({ page }) => {
  await page.goto(`/folder/${folder}`);
  const nav = page.locator("corestone-sidebar");
  const bar = page.locator("[data-test=nav-splitter]");
  const width = async () => (await nav.boundingBox())!.width;
  const initial = await width();
  const box = (await bar.boundingBox())!;
  await page.mouse.move(box.x + 3, box.y + box.height / 2);
  await page.mouse.down();
  await page.mouse.move(box.x + 123, box.y + box.height / 2, { steps: 5 });
  await page.mouse.up();
  expect(await width()).toBeGreaterThan(initial + 100);
  const dragged = await width();
  await page.reload();
  await expect.poll(width).toBeCloseTo(dragged, -1);
  await bar.focus();
  await page.keyboard.press("ArrowLeft");
  expect(await width()).toBeLessThan(dragged);
  await bar.dblclick();
  await expect.poll(width).toBeCloseTo(initial, -1);
  // hidden with the navigation
  await page.getByRole("button", { name: "Toggle navigation" }).click();
  await expect(bar).toBeHidden();
});

test("columns and sorting: a right click on a header, the dialog, saved views and the one a table starts with", async ({ page }) => {
  const sub = `${folder}/views`;
  await post("/entries", { path: sub, type: "req", title: `Low ${id}`, fields: { priority: "low", rationale: "why low" } });
  await post("/entries", { path: sub, type: "req", title: `High ${id}`, fields: { priority: "high", rationale: "why high" } });
  await page.goto(`/folder/${sub}`);
  const table = page.locator("corestone-overview table.grid");
  const heads = () => table.locator("thead th[data-col]").evaluateAll((ths) => ths.map((th) => (th as HTMLElement).dataset.col));
  await expect(table.locator("tbody tr")).toHaveCount(2);
  const menu = page.locator(".header-menu");
  // the menu of a header: sort by it, hide it, the dialog
  await table.locator('th[data-col="$title"]').click({ button: "right" });
  await expect(menu.locator("[data-test=col-sort-asc]")).toHaveText("Sort ascending by Title");
  await menu.locator("[data-test=col-hide]").click();
  await expect(menu).toHaveCount(0);
  await expect(table.locator('th[data-col="$title"]')).toHaveCount(0);
  // the dialog: every column, the fields not shown yet among them; shown, moved, sorted
  await table.locator('th[data-col="$hid"]').click({ button: "right" });
  await menu.locator("[data-test=col-dialog]").click();
  const dialog = page.locator("[data-test=columns-dialog]");
  const item = (col: string) => dialog.locator(`.cd-cols li[data-col="${col}"]`);
  await expect(item("$title").locator("input")).not.toBeChecked();
  await expect(item("rationale").locator("input")).not.toBeChecked();
  await item("$title").locator("input").check();
  await item("rationale").locator("input").check();
  await item("rationale").locator(".cd-grip").dragTo(item("$hid"));
  await expect(dialog.locator(".cd-cols li").first()).toHaveAttribute("data-col", "rationale");
  await item("$type").locator("input").focus();
  await page.keyboard.press("Alt+ArrowUp"); // the keyboard moves it too
  await dialog.getByLabel("Sort level 1").selectOption("priority");
  await dialog.getByLabel("Direction 1").selectOption("desc");
  // saved as a view, which the table then shows
  await dialog.locator("[data-test=cd-name]").fill("Reasons");
  await dialog.locator("[data-test=cd-save-as]").click();
  await expect(dialog).toHaveCount(0);
  await expect(table.locator('th[data-col="priority"]')).toHaveAttribute("aria-sort", "descending");
  expect((await heads()).slice(0, 4)).toEqual(["rationale", "$hid", "$type", "$title"]);
  // the views are in the menu, the shown one checked
  await table.locator('th[data-col="$hid"]').click({ button: "right" });
  await expect(menu.locator("[data-test=col-view]")).toHaveText(["Reasons"]);
  await expect(menu.locator("[data-test=col-view]")).toHaveAttribute("aria-checked", "true");
  await page.keyboard.press("Escape");
  await expect(menu).toHaveCount(0);
  // the table starts with it: what is changed afterwards is gone after a reload
  await table.locator('th[data-col="$hid"]').click({ button: "right" });
  await menu.locator("[data-test=col-dialog]").click();
  await expect(dialog.locator("[data-test=cd-view]")).toHaveValue("Reasons");
  await dialog.locator("[data-test=cd-start]").check();
  await dialog.locator("[data-test=cd-ok]").click();
  await table.locator('th[data-col="rationale"]').click({ button: "right" });
  await menu.locator("[data-test=col-hide]").click();
  await expect(table.locator('th[data-col="rationale"]')).toHaveCount(0);
  await page.reload();
  await expect(table.locator("tbody tr")).toHaveCount(2);
  expect((await heads())[0]).toBe("rationale");
  // the ✕ (and Escape) close without a change; a view is deleted in the dialog
  await table.locator('th[data-col="$hid"]').click({ button: "right" });
  await menu.locator("[data-test=col-dialog]").click();
  await item("rationale").locator("input").uncheck();
  await dialog.locator("[data-test=dialog-close]").click();
  await expect(dialog).toHaveCount(0);
  expect((await heads())[0]).toBe("rationale");
  await table.locator('th[data-col="$hid"]').click({ button: "right" });
  await menu.locator("[data-test=col-dialog]").click();
  await dialog.locator("[data-test=cd-delete]").click();
  await expect(dialog.locator("[data-test=cd-view]")).toHaveValue("");
  await page.keyboard.press("Escape");
  await table.locator('th[data-col="$hid"]').click({ button: "right" });
  await expect(menu.locator("[data-test=col-view]")).toHaveCount(0);
  await page.keyboard.press("Escape");
});

test("table headers sort ascending and descending, columns resize, and both are remembered", async ({ page }) => {
  const sub = `${folder}/sorting`;
  await post("/entries", { path: sub, type: "req", title: `Mu 10 ${id}`, fields: { priority: "low", effort: 10 } });
  await post("/entries", { path: sub, type: "req", title: `alpha ${id}`, fields: { priority: "high", effort: 9 } });
  await post("/entries", { path: sub, type: "tc", title: `Mu 9 ${id}` });
  await post("/entries", { path: sub, type: "tc", title: `Zeta ${id}` });
  await page.goto(`/folder/${sub}`);
  const header = (col: string) => page.locator(`corestone-overview table.grid th[data-col="${col}"]`);
  const column = (col: string) => page.evaluate((c) => {
    const i = document.querySelector<HTMLTableCellElement>(`corestone-overview table.grid th[data-col="${c}"]`)!.cellIndex;
    return [...document.querySelectorAll<HTMLTableRowElement>("corestone-overview table.grid tbody tr:not(.placeholder)")].map((tr) => tr.cells[i].innerText.trim());
  }, col);
  const titles = async () => (await column("$title")).map((t) => t.replace(/^[EDLC]\s*/, ""));
  const names = [`alpha ${id}`, `Mu 9 ${id}`, `Mu 10 ${id}`, `Zeta ${id}`]; // case-insensitive, natural number order
  await expect(page.locator("corestone-overview table.grid tbody tr")).toHaveCount(4);
  await header("$title").locator(".th-sort").click();
  await expect(header("$title")).toHaveAttribute("aria-sort", "ascending");
  await expect.poll(titles).toEqual(names);
  await header("$title").locator(".th-sort").click();
  await expect(header("$title")).toHaveAttribute("aria-sort", "descending");
  await expect.poll(titles).toEqual([...names].reverse());
  // numbers sort by value and empty cells stay last in both directions
  await header("effort").locator(".th-sort").click();
  await expect.poll(() => column("effort")).toEqual(["9", "10", "", ""]);
  await header("effort").locator(".th-sort").click();
  await expect.poll(() => column("effort")).toEqual(["10", "9", "", ""]);
  await expect(header("$title")).toHaveAttribute("aria-sort", "none");
  // drag the title column's edge
  const width = async () => (await header("$title").boundingBox())!.width;
  const before = await width();
  const edge = (await header("$title").locator(".col-resize").boundingBox())!;
  await page.mouse.move(edge.x + 3, edge.y + edge.height / 2);
  await page.mouse.down();
  await page.mouse.move(edge.x + 123, edge.y + edge.height / 2, { steps: 5 });
  await page.mouse.up();
  await expect(header("effort")).toHaveAttribute("aria-sort", "descending"); // the drag did not sort
  expect(await width()).toBeCloseTo(before + 120, -1);
  const dragged = await width();
  await page.reload();
  await expect(page.locator("corestone-overview table.grid tbody tr")).toHaveCount(4);
  await expect.poll(width).toBeCloseTo(dragged, -1);
  await expect(header("effort")).toHaveAttribute("aria-sort", "descending");
  await expect.poll(() => column("effort")).toEqual(["10", "9", "", ""]);
  // double-click fits the column to its content
  await header("$title").locator(".col-resize").dblclick();
  await expect.poll(width).toBeLessThan(dragged);
  await expect(header("effort")).toHaveAttribute("aria-sort", "descending");
});

// The repository root holds every artifact the suite created, so the
// lazily loaded table renders a row only once it is scrolled into view.
async function scrollToRow(page: Page, text: string) {
  const row = page.locator("corestone-overview table.grid tbody tr:not(.placeholder)", { hasText: text });
  const body = page.locator("corestone-overview .ctable-body");
  await expect(page.locator("corestone-overview table.grid tbody tr").first()).toBeVisible();
  await body.evaluate((el) => { el.scrollTop = 0; });
  await expect.poll(async () => {
    if (await row.count()) return true;
    const more = await body.evaluate((el) => {
      const before = el.scrollTop;
      el.scrollTop = before + el.clientHeight * 0.8;
      return el.scrollTop > before;
    });
    return more ? false : await row.count() > 0;
  }, { timeout: 30000, intervals: [150] }).toBe(true);
  await row.scrollIntoViewIfNeeded();
  return row;
}

test("opening an artifact keeps the folder, the navigation and the table as they are", async ({ page }) => {
  await page.goto(`/?subtree=1`);
  const row = await scrollToRow(page, `Beta two ${id}`);
  await expect(row).toBeVisible();
  await expect(page.locator(".tree .row.selected")).toContainText("Repository");
  let searches = 0;
  page.on("request", (r) => { if (/\/api\/(repository\/(search|query)|search)/.test(r.url())) searches++; });
  await row.click();
  await expect(page.locator("corestone-detail [data-test=title]")).toHaveValue(`Beta two ${id}`);
  await expect(page).not.toHaveURL(/folder=/);
  await expect(page.locator(".tree .row.selected")).toContainText("Repository");
  await expect(page.locator("header .crumbs")).toContainText("Repository");
  await (await scrollToRow(page, `Alpha one ${id}`)).click();
  await expect(page.locator("corestone-detail [data-test=title]")).toHaveValue(`Alpha one ${id}`);
  await expect(page.locator(".tree .row.selected")).toContainText("Repository");
  expect(searches).toBe(0);
});

test("query builder: criteria as buttons, NOT, the operator between them, a range, as text", async ({ page }) => {
  const own = `${folder}/builder`;
  await post("/entries", { path: own, type: "req", title: `Alpha one ${id}`, fields: { priority: "high", effort: 1 } });
  await post("/entries", { path: own, type: "req", title: `Beta two ${id}`, fields: { priority: "low", effort: 2 } });
  await post("/entries", { path: own, type: "tc", title: `Gamma test ${id}` });
  await post("/documents", { path: own, type: "spec", title: `Delta doc ${id}` });
  await page.goto(`/folder/${own}`);
  const rows = page.locator("corestone-overview table.grid tbody tr");
  const clauses = page.locator("[data-test=query-clause]");
  await expect(rows).toHaveCount(4);
  // nothing hangs below the field while nothing is open
  await expect(page.locator("corestone-query-field .ui-pop")).toHaveCount(2);
  await expect(page.locator("corestone-query-field .ui-pop:visible")).toHaveCount(0);
  // "+" offers the fields; an enumeration offers its values
  await page.locator("[data-test=query-add]").click();
  await expect(page.locator("[data-test=query-fields] .mi[data-field=finished]")).toBeVisible();
  // under the groups of the columns dialog: what every artifact has, what only entries have, the fields
  await expect(page.locator("[data-test=query-group]").first()).toHaveText("General");
  await expect(page.locator("[data-test=query-group]").nth(1)).toHaveText("Entry");
  await expect(page.locator("[data-test=query-fields] .mi[data-field=base]")).toHaveAttribute("data-group", "Entry");
  await expect(page.locator("[data-test=query-fields] .mi[data-field=priority]")).toHaveAttribute("data-group", "Entry field");
  // a heading closes and opens its group; what is closed stays closed for the session, in every list of fields
  const entryGroup = page.locator("[data-test=query-group]", { hasText: /^Entry$/ });
  await entryGroup.click();
  await expect(entryGroup).toHaveAttribute("aria-expanded", "false");
  await expect(page.locator("[data-test=query-fields] .mi[data-field=base]")).toHaveCount(0);
  await expect(page.locator("[data-test=query-fields] .mi[data-field=finished]")).toBeVisible();
  await page.locator("[data-test=query-find]").fill("based"); // a name typed is found in a closed group too
  await expect(page.locator("[data-test=query-fields] .mi[data-field=base]")).toBeVisible();
  await page.locator("[data-test=query-find]").fill("");
  await page.reload();
  await page.locator("[data-test=query-add]").click();
  await expect(entryGroup).toHaveAttribute("aria-expanded", "false");
  await entryGroup.click();
  await expect(page.locator("[data-test=query-fields] .mi[data-field=base]")).toBeVisible();
  await page.reload(); // (the list opens with the search box focused again)
  await page.locator("[data-test=query-add]").click();
  await expect(entryGroup).toHaveAttribute("aria-expanded", "true");
  // the list is narrowed by a part of the name, anywhere in it
  await expect(page.locator("[data-test=query-find]")).toBeFocused();
  await page.locator("[data-test=query-find]").fill("IT");
  await expect(page.locator("[data-test=query-fields] .mi")).toHaveText(["Title", "Priority"]);
  await page.locator("[data-test=query-find]").fill("nosuch");
  await expect(page.locator("[data-test=query-fields]")).toContainText("No field with this name");
  await page.locator("[data-test=query-find]").fill("prio");
  await page.keyboard.press("Enter"); // the first one found
  await page.locator("[data-test=query-editor] .enum-option[data-value=high]").click();
  await page.locator("[data-test=query-apply]").click();
  await expect(clauses).toHaveText(["Priority: high"]);
  await expect(rows).toHaveCount(1);
  await expect(page).toHaveURL(/q=priority%3Ahigh/);
  // a number between two values is one criterion
  await page.locator("[data-test=query-add]").click();
  await page.locator("[data-test=query-fields] .mi[data-field=effort]").click();
  await page.locator("[data-test=query-compare]").selectOption("between");
  await page.locator("[data-test=query-editor] [data-test=query-value]").nth(0).fill("2");
  await page.locator("[data-test=query-editor] [data-test=query-value]").nth(1).fill("5");
  await page.keyboard.press("Enter");
  await expect(clauses).toHaveText(["Priority: high", "Effort: 2 – 5"]);
  await expect(page.locator(".toolbar .hint")).toContainText("0 entries and docs");
  // the operator between two criteria is chosen from its alternatives
  await expect(page.locator("[data-test=query-join]")).toHaveText("AND");
  await page.locator("[data-test=query-join]").click();
  await page.locator("[data-test=query-join-or]").click();
  await expect(page.locator("[data-test=query-join]")).toHaveText("OR");
  await expect(page.locator("corestone-query-field .ui-pop:visible")).toHaveCount(0);
  await expect(rows).toHaveCount(2);
  // NOT only stands on a criterion when it is on: switched on in the editor, off by a click on it
  await expect(page.locator("[data-test=query-not]")).toHaveCount(0);
  await clauses.first().click();
  await page.locator("[data-test=query-editor-not]").click();
  await page.locator("[data-test=query-apply]").click();
  await expect(page.locator("[data-test=query-not]")).toHaveCount(1);
  await expect(rows).toHaveCount(3);
  await page.locator("[data-test=query-not]").click();
  await expect(page.locator("[data-test=query-not]")).toHaveCount(0);
  await expect(rows).toHaveCount(2);
  await clauses.first().click();
  await page.locator("[data-test=query-editor-not]").click();
  await page.locator("[data-test=query-apply]").click();
  await expect(page.locator("[data-test=query-not]").first()).toHaveAttribute("aria-pressed", "true");
  await expect(rows).toHaveCount(3);
  // a criterion opens its editor again; the criteria survive a reload
  await clauses.first().click();
  await page.locator("[data-test=query-editor] .enum-option[data-value=low]").click();
  await page.locator("[data-test=query-apply]").click();
  await expect(clauses.first()).toHaveText("Priority: low, high");
  await expect.poll(() => new URL(page.url()).searchParams.get("q")).toContain("priority:(low high)"); // the query runs
  await page.reload();
  await expect(clauses).toHaveCount(2);
  await expect(rows).toHaveCount(3);
  // the whole query as text
  await page.locator("[data-test=query-as-text]").click();
  await expect(page.locator("[data-test=search]")).toHaveValue("NOT priority:(low high) OR (effort:>=2 AND effort:<=5)");
  await expect(clauses).toHaveCount(0);
  // the criteria used last are offered again beside the fields, the newest first; a pinned one is kept
  await page.locator("[data-test=search]").fill("");
  await page.locator("[data-test=query-add]").click();
  const kept = page.locator("[data-test=query-history-item]");
  await expect(kept).toHaveText(["NOT Priority: low, high", "NOT Priority: high", "Effort: 2 – 5", "Priority: high"]);
  // NOT is also set in the editor, so a criterion with NOT can be made in one go, and pinned
  await page.locator("[data-test=query-fields] .mi[data-field=priority]").click();
  await page.locator("[data-test=query-editor-not]").click();
  await page.locator("[data-test=query-editor] .enum-option[data-value=low]").click();
  await page.locator("[data-test=query-apply]").click();
  await expect(clauses).toHaveText(["Priority: low"]);
  await expect(page.locator("[data-test=query-not]")).toHaveAttribute("aria-pressed", "true");
  await expect(rows).toHaveCount(3);
  await clauses.first().click();
  await expect(page.locator("[data-test=query-editor-not]")).toHaveAttribute("aria-pressed", "true");
  await page.keyboard.press("Escape");
  await page.locator("[data-test=query-clear]").click();
  await page.locator("[data-test=query-add]").click();
  await expect(kept.first()).toHaveText("NOT Priority: low");
  await page.locator("[data-test=query-pin]").nth(4).click();
  await expect(kept).toHaveText(["Priority: high", "NOT Priority: low", "NOT Priority: low, high", "NOT Priority: high", "Effort: 2 – 5"]);
  await kept.first().click();
  await expect(clauses).toHaveText(["Priority: high"]);
  await expect(rows).toHaveCount(1);
  await page.locator("[data-test=query-clear]").click();
  await expect(rows).toHaveCount(4);
  // a date: typed, or a day from the browser's picker behind the calendar button
  await page.locator("[data-test=query-add]").click();
  await page.locator("[data-test=query-fields] .mi[data-field=created]").click();
  await expect(page.locator("[data-test=query-calendar] svg")).toBeVisible();
  await page.locator("[data-test=query-editor] .qb-day").evaluate((el: HTMLInputElement) => { el.value = "2020-02-03"; el.dispatchEvent(new Event("change", { bubbles: true })); });
  await expect(page.locator("[data-test=query-editor] [data-test=query-value]")).toHaveValue("2020-02-03");
  await page.locator("[data-test=query-compare]").selectOption(">=");
  await page.locator("[data-test=query-apply]").click();
  await expect(clauses).toHaveText(["Created ≥ 2020-02-03"]);
  await expect(rows).toHaveCount(4);
  await page.locator("[data-test=query-as-text]").click();
  await expect(page.locator("[data-test=search]")).toHaveValue("created:>=2020-02-03");
  // typed text stays beside the criteria: a criterion added joins it by AND
  await page.locator("[data-test=search]").fill("title:beta");
  // the list of fields is a menu: the arrow keys move through it, Escape closes it
  await page.locator("[data-test=query-add]").click();
  await page.keyboard.press("Escape");
  await expect(page.locator("[data-test=query-fields]")).toBeHidden();
  await page.locator("[data-test=query-add]").click();
  await page.locator("[data-test=query-add]").click(); // a second click closes it too
  await expect(page.locator("[data-test=query-fields]")).toBeHidden();
  await page.locator("[data-test=query-add]").click();
  await page.locator("[data-test=query-find]").fill("i");
  await page.keyboard.press("ArrowDown");
  await expect(page.locator("[data-test=query-fields] .mi").first()).toBeFocused();
  await page.keyboard.press("ArrowUp"); // round to the last one
  await expect(page.locator("[data-test=query-fields] .mi").last()).toBeFocused();
  await page.locator("[data-test=query-find]").fill("finished");
  await page.keyboard.press("ArrowDown");
  await page.keyboard.press("Enter");
  await page.locator("[data-test=query-no]").click();
  await expect(clauses).toHaveText(["Finished: no"]);
  await expect(page.locator("[data-test=search]")).toHaveValue("title:beta");
  await expect(rows).toHaveCount(1);
  await expect(page).toHaveURL(/q=finished%3Afalse\+AND\+title%3Abeta|q=finished%3Afalse%20AND%20title%3Abeta/);
  // a single word beside the criteria narrows them; Enter runs it, and it survives a reload with them
  await page.locator("[data-test=search]").fill("alpha");
  await page.locator("[data-test=search]").press("Enter");
  await expect(rows).toHaveCount(1);
  await expect(rows.first()).toContainText(`Alpha one ${id}`);
  await page.locator("[data-test=search]").fill("");
  await page.locator("[data-test=search]").press("Enter");
  await expect(page).toHaveURL(/q=finished%3Afalse(&|$)/);
  await page.reload();
  await expect(clauses).toHaveText(["Finished: no"]);
  await expect(page.locator("[data-test=search]")).toHaveValue("");
  // removing the last criterion keeps what is typed
  await page.locator("[data-test=search]").fill("gamma");
  await page.locator("[data-test=search]").press("Enter");
  await page.locator("[data-test=query-remove]").click();
  await expect(clauses).toHaveCount(0);
  await expect(page.locator("[data-test=search]")).toHaveValue("gamma");
  await expect(rows).toHaveCount(1);
});

test("query builder: based on and base of are chosen in the artifact picker", async ({ page }) => {
  const own = `${folder}/overlays`;
  const base = await post("/entries", { path: own, type: "req", title: `Base ${id}`, fields: { priority: "high" } });
  const overlay = await post("/entries", { path: own, type: "req", title: `Overlay ${id}`, base: base.meta.guid, fields: {} });
  await post("/entries", { path: own, type: "req", title: `Alone ${id}`, fields: { priority: "low" } });
  await page.goto(`/folder/${own}`);
  const rows = page.locator("corestone-overview table.grid tbody tr");
  await expect(rows).toHaveCount(3);
  // based on: the picker offers only entries something is based on
  await page.locator("[data-test=query-add]").click();
  await page.locator('[data-test=query-fields] .mi[data-field="base"]').click();
  await page.locator("[data-test=query-pick]").click();
  const offered = page.locator("corestone-picker table.grid tbody tr");
  await page.locator("corestone-picker input[type=search]").fill(id);
  await expect(offered).toHaveCount(1);
  await offered.first().click();
  await expect(page.locator("[data-test=query-clause]")).toHaveText([`Based on: ${base.meta.hid}`]);
  await expect(rows).toHaveCount(1);
  await expect(rows.first()).toContainText(`Overlay ${id}`);
  // base of: only entries that have a base; closing the picker without a choice changes nothing
  await page.locator("[data-test=query-clear]").click();
  await page.locator("[data-test=query-add]").click();
  await page.locator('[data-test=query-fields] .mi[data-field="~base"]').click();
  await page.locator("[data-test=query-pick]").click();
  await page.keyboard.press("Escape");
  await expect(page.locator("corestone-picker")).toHaveCount(0);
  await expect(page.locator("[data-test=query-clause]")).toHaveCount(0);
  await page.locator("[data-test=query-add]").click();
  await page.locator('[data-test=query-fields] .mi[data-field="~base"]').click();
  await page.locator("[data-test=query-pick]").click();
  await page.locator("corestone-picker input[type=search]").fill(id);
  await expect(offered).toHaveCount(1);
  await offered.first().click();
  await expect(page.locator("[data-test=query-clause]")).toHaveText([`Base of: ${overlay.meta.hid}`]);
  await expect(rows).toHaveCount(1);
  await expect(rows.first()).toContainText(`Base ${id}`);
});

test("query builder: links by their ends and role, comments by what they are on, each end a query of its own", async ({ page }) => {
  const own = `${folder}/trace`;
  const high = await post("/entries", { path: own, type: "req", title: `Trace high ${id}`, fields: { priority: "high" } });
  const low = await post("/entries", { path: own, type: "req", title: `Trace low ${id}`, fields: { priority: "low" } });
  const a = await post("/entries", { path: own, type: "tc", title: `Trace A ${id}` });
  const b = await post("/entries", { path: own, type: "tc", title: `Trace B ${id}` });
  const verifies = await post("/links", { type: "verifies", source: a.meta.guid, target: high.meta.guid });
  await post("/links", { type: "verifies", source: b.meta.guid, target: low.meta.guid });
  await post("/comments", { subject: high.meta.guid, text: "on the high one" });
  await post("/comments", { subject: low.meta.guid, text: "on the low one" });
  await post("/comments", { subject: verifies.meta.guid, text: "on the link" });
  const rows = page.locator("corestone-overview table.grid tbody tr");
  const clauses = page.locator("corestone-overview .query-field > .qf-box [data-test=query-clause]");
  const fields = page.locator("corestone-overview [data-test=query-fields]").first();
  const end = page.locator("[data-test=query-end]");
  // links: from, role and to; nothing that only entries have
  // (links and comments are found in the folder where their types are defined)
  await page.goto(`/folder/${folder}?kind=link&subtree=1`);
  await page.locator("[data-test=query-add]").first().click();
  await expect(fields.locator(".mi").nth(0)).toHaveText("From");
  await expect(fields.locator(".mi").nth(1)).toHaveText("Role");
  await expect(fields.locator(".mi").nth(2)).toHaveText("To");
  await expect(fields.locator("[data-test=query-group]").first()).toHaveText("Link");
  await expect(fields.locator('.mi[data-field="created"]')).toHaveAttribute("data-group", "General");
  await expect(fields.locator('.mi[data-field="title"], .mi[data-field="base"], .mi[data-field="finished"]')).toHaveCount(0);
  // from: a query typed in the end's own field
  await fields.locator('.mi[data-field="source"]').click();
  await end.locator("input[data-test=search]").fill(`A ${id}`);
  await end.locator("input[data-test=search]").press("Enter");
  await page.locator("[data-test=query-apply]").click();
  await expect(clauses).toHaveText([`From: A ${id}`]);
  await expect(rows).toHaveCount(1);
  // to: a query built in the end's own field, with the fields of entries but no picker
  await page.locator("[data-test=query-add]").first().click();
  await fields.locator('.mi[data-field="target"]').click();
  await end.locator("[data-test=query-add]").click();
  const endFields = end.locator("[data-test=query-fields]");
  await expect(endFields.locator('.mi[data-field="priority"]')).toBeVisible();
  await expect(endFields.locator('.mi[data-field="base"], .mi[data-field="source"]')).toHaveCount(0);
  await endFields.locator('.mi[data-field="priority"]').click();
  await end.locator("[data-test=query-editor] .enum-option[data-value=low]").click();
  await end.locator("[data-test=query-apply]").click();
  await expect(end.locator("[data-test=query-clause]")).toHaveText(["Priority: low"]);
  await page.locator("[data-test=query-apply]").last().click();
  await expect(clauses).toHaveText([`From: A ${id}`, "To: Priority: low"]);
  await expect(rows).toHaveCount(0); // A verifies the high one
  await expect(page).toHaveURL(/target%3A%28priority%3Alow%29/);
  // the end's criteria come back when it is changed: high
  await clauses.nth(1).click();
  await end.locator("[data-test=query-clause]").click();
  await end.locator("[data-test=query-editor] .enum-option[data-value=low]").click();
  await end.locator("[data-test=query-editor] .enum-option[data-value=high]").click();
  await end.locator("[data-test=query-apply]").click();
  await page.locator("[data-test=query-apply]").last().click();
  await expect(clauses).toHaveText([`From: A ${id}`, "To: Priority: high"]);
  await expect(rows).toHaveCount(1);
  await expect(rows.first()).toContainText(a.meta.hid!);
  await expect(rows.first()).toContainText(high.meta.hid!);
  // comments: what they are on
  await page.goto(`/folder/${folder}?kind=comment&subtree=1`);
  await page.locator("[data-test=query-add]").first().click();
  await expect(fields.locator(".mi").first()).toHaveText("On");
  await expect(fields.locator('.mi[data-field="title"], .mi[data-field="base"]')).toHaveCount(0);
  await fields.locator('.mi[data-field="subject"]').click();
  await end.locator("input[data-test=search]").fill(`(Trace ${id}) AND priority:low`);
  await end.locator("input[data-test=search]").press("Enter");
  await page.locator("[data-test=query-apply]").click();
  await expect(rows).toHaveCount(1);
  await expect(rows.first()).toContainText("on the low one");
  // what a comment is on can be of any kind: here a link (one of the high one's)
  await clauses.first().click();
  await end.locator("input[data-test=search]").fill(""); // the typed query goes
  await end.locator("[data-test=query-add]").click();
  await expect(end.locator("[data-test=query-fields] .mi").first()).toHaveText("Kind");
  await end.locator('[data-test=query-fields] .mi[data-field="kind"]').click();
  await expect(end.locator("[data-test=query-editor] .enum-option")).toHaveText([/Entry$/, /Document$/, /Link$/, /Comment$/]);
  await end.locator("[data-test=query-editor] .enum-option[data-value=link]").click();
  await end.locator("[data-test=query-apply]").click();
  await page.locator("[data-test=query-apply]").last().click();
  await expect(clauses).toHaveText(["On: Kind: Link"]);
  await expect(page).toHaveURL(/subject%3A%28kind%3Alink%29/);
  await expect(rows.filter({ hasText: "on the link" })).toHaveCount(1);
  await expect(rows.filter({ hasText: "on the low one" })).toHaveCount(0);
  // asked for links there, the end offers the fields of links: their ends and role, one level deeper
  await clauses.first().click();
  await end.locator("[data-test=query-add]").click();
  await expect(end.locator('[data-test=query-fields] .mi[data-field="source"]')).toBeVisible();
  await expect(end.locator('[data-test=query-fields] .mi[data-field="coverage"]')).toBeVisible();
  await expect(end.locator('[data-test=query-fields] .mi[data-field="priority"], [data-test=query-fields] .mi[data-field="title"]')).toHaveCount(0);
  await page.keyboard.press("Escape");
  await page.keyboard.press("Escape");
  // each kind keeps its own query: the links' comes back, the comments' too
  const kind = page.locator("[data-test=kind]");
  const show = async (k: string) => { await kind.click(); await page.locator(`[data-test=kind-menu] [data-test=kind-${k}]`).click(); await expect(kind).toHaveAttribute("data-kind", k); };
  await show("link");
  await expect(page).toHaveURL(/target%3A%28priority%3Ahigh%29/);
  await expect(clauses).toHaveText([`From: A ${id}`, "To: Priority: high"]);
  await show("all");
  await expect(clauses).toHaveCount(0);
  await expect(page.locator("corestone-overview .query-field > .qf-box input[data-test=search]")).toHaveValue("");
  await show("comment");
  await expect(clauses).toHaveText(["On: Kind: Link"]);
});

test("menus of the toolbar and the entry: a second click and Escape close them, the arrow keys move", async ({ page }) => {
  await page.goto(`/folder/${folder}?subtree=1`);
  const add = page.locator("[data-test=new]");
  const any = page.locator("[data-test=new-any]");
  await add.click();
  await expect(any).toBeVisible();
  await expect(add).toHaveAttribute("aria-expanded", "true");
  await expect(page.locator("corestone-overview .ui-menu .group").first()).toHaveText(`in ${folder}`);
  await add.click(); // a second click closes it
  await expect(any).toBeHidden();
  await expect(add).toHaveAttribute("aria-expanded", "false");
  await add.click();
  await page.keyboard.press("ArrowUp"); // from the first item round to the last
  await expect(any).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(any).toBeHidden();
  await expect(add).toBeFocused();
  await add.click();
  await page.locator("[data-test=count]").click(); // a click elsewhere closes it
  await expect(any).toBeHidden();
  // the entry's actions open towards the left, inside the window
  await page.locator("corestone-overview table.grid tbody tr", { hasText: `Alpha one ${id}` }).click();
  const actions = page.locator("corestone-detail [data-test=actions]");
  await actions.click();
  const remove = page.locator("[data-test=delete]");
  await expect(remove).toBeVisible();
  const box = (await remove.boundingBox())!, button = (await actions.boundingBox())!;
  expect(Math.round(box.x + box.width)).toBeLessThanOrEqual(Math.round(button.x + button.width));
  await actions.click();
  await expect(remove).toBeHidden();
});

test("links to other frontends: administration in the profile menu, views in the sidebar, by folder", async ({ page }) => {
  // what the server would list for this user (docs/FRONTENDS.md)
  await page.route("**/api/frontends", (r) => r.fulfill({ json: { links: [
    { frontend: "admin", target: "cs-ext-admin", label: "Administration", icon: "gear", href: "/admin/?folder={folder}", order: 1, scopes: [], excludedScopes: [`${folder}/closed`] },
    { frontend: "risk", target: "cs-ext-views", label: "Risk matrix", icon: "risk", href: "/views/risk/?{context}", order: 10, scopes: [folder], excludedScopes: [] },
    { frontend: "odd", target: "no-such-place", label: "Nowhere", href: "/odd/", order: 1, scopes: [], excludedScopes: [] },
  ] } }));
  const warnings: string[] = [];
  page.on("console", (m) => { if (m.type() === "warning") warnings.push(m.text()); });
  await page.goto(`/folder/${folder}/sub`);

  // the view link sits between the folders and the types, its context filled in
  const view = page.locator("#cs-ext-views [data-test=ext-link]");
  await expect(view).toHaveText("Risk matrix");
  // its icon is a repository icon, looked up from the current folder
  await expect(view.locator("img.ext-icon")).toHaveAttribute("src", `/api/icons/risk?path=${encodeURIComponent(folder + "/sub")}`);
  await expect(view).toHaveAttribute("href", `/views/risk/?folder=${encodeURIComponent(folder + "/sub")}`);
  expect(await page.evaluate(() => {
    const sections = [...document.querySelectorAll("corestone-sidebar .nav-section")];
    return sections.map((s) => s.id || s.querySelector(".nav-title")?.textContent?.trim().slice(0, 7).toLowerCase());
  })).toEqual(["folders", "cs-ext-views", "by type"]);

  // the administration link is an item of the profile menu, after the user's own
  await page.locator("[data-test=user]").click();
  const menu = page.locator("[data-test=profile-menu]");
  await expect(menu.locator("button")).toHaveText([/Your name and theme/, "Administration"]);
  await expect(menu.locator("#cs-ext-admin [data-test=ext-link]")).toHaveText("Administration");
  await expect(menu.locator("[data-test=ext-link] img.ext-icon")).toHaveAttribute("src", /^\/api\/icons\/gear\?path=/);
  await page.keyboard.press("ArrowDown");
  await expect(menu.locator("[data-test=ext-link]")).toBeFocused();
  // it leads into the frontend, on the current folder
  await page.route("**/admin/**", (r) => r.fulfill({ contentType: "text/html", body: "<p id=there>admin</p>" }));
  await page.keyboard.press("Enter");
  await expect(page).toHaveURL(new RegExp(`/admin/\\?folder=${encodeURIComponent(folder + "/sub")}$`));
  await expect(page.locator("#there")).toBeVisible();

  // outside their scopes the links are gone, and an empty place takes no room
  await page.goto("/");
  await expect(page.locator("corestone-sidebar .nav-section").first()).toBeVisible();
  await expect(page.locator("#cs-ext-views")).toHaveCount(0);
  await page.goto(`/folder/${folder}/closed`);
  await expect(page.locator("#cs-ext-views")).toHaveCount(1);
  await page.locator("[data-test=user]").click();
  await expect(page.locator("[data-test=profile-menu] button")).toHaveCount(1);
  expect(warnings.some((w) => w.includes('no place "no-such-place"'))).toBe(true);
});
