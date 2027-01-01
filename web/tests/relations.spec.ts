import { answerPrompt, api, expect, get, post, seedDomain, stamp, test } from "./fixtures";

// Workflows, relationships, overlays, HID renames, moves and folder moves.

const id = stamp();
const folder = `rel-${id}`;
const prefix = "R" + id.slice(-3).toUpperCase();

test.beforeAll(async () => {
  await seedDomain(folder, prefix);
});

test("two workflow fields on one artifact, with diagram and rework", async ({ page }) => {
  const e = await post("/entries", { path: folder, type: "req", title: "Two workflows", fields: { priority: "low" } });
  await page.goto(`/artifact/${e.meta.guid}`);
  const dev = page.locator(".workflow[data-workflow=status]");
  const pub = page.locator(".workflow[data-workflow=publication]");
  await expect(dev.locator(".pill.state")).toHaveText("open");
  await expect(pub.locator(".pill.state")).toHaveText("draft");
  // both transitions wait for Save and are published in one commit
  await pub.locator("select").selectOption("release");
  await expect(pub.locator("[data-test=pending-state-publication]")).toHaveText("released");
  await expect(dev.locator(".pill.state")).toHaveText("open"); // untouched
  await dev.locator("select").selectOption("submit");
  await expect(dev.locator("[data-test=pending-state-status]")).toHaveText("review");
  await expect(page.locator("[data-test=save]")).toHaveAttribute("title", /2 transitions/);
  await page.locator("[data-test=save]").click();
  await expect(page.locator("[data-test=save]")).toHaveText("Saved");
  await expect(pub.locator(".pill.state")).toHaveText("released");
  await expect(dev.locator(".pill.state")).toHaveText("review");
  await expect(dev.locator("select option")).toHaveCount(3); // placeholder + approve + rework
  await dev.locator("select").selectOption("rework");
  await page.locator("[data-test=save]").click();
  await expect(page.locator("[data-test=save]")).toHaveText("Saved");
  await expect(dev.locator(".pill.state")).toHaveText("open");
  await dev.locator("button", { hasText: "diagram" }).click();
  await expect(dev.locator(".wf-state")).toHaveCount(3);
  await expect(dev.locator(".wf-state.current")).toHaveText("open");
  await expect(dev.locator(".wf-edge", { hasText: "open → review" })).toBeVisible();
  await dev.locator("button", { hasText: "diagram" }).click();
  await expect(dev.locator(".wf-diagram")).toHaveCount(0);
  // the field holds the state, the transition that led to it and the state before
  const stored = await get<{ data: { fields: Record<string, unknown> } }>(`/entries/${e.meta.guid}`);
  expect(stored.data.fields.status).toEqual({ state: "open", transition: "rework", previous: "review" });
  expect(stored.data.fields.publication).toEqual({ state: "released", transition: "release", previous: "draft" });
  await page.locator(".quicklinks a", { hasText: "History" }).click();
  await expect(page.locator("#sec-history .history-row", { hasText: "status: review to open" })).toHaveCount(1);
  // the overview's State column shows the fields in the type's order (status before publication), named by the field
  await page.goto(`/folder/${folder}`);
  const pills = page.locator("corestone-overview table.grid tbody tr", { hasText: "Two workflows" }).locator(".pill.state");
  await expect(pills).toHaveText(["open", "released"]);
  await expect(pills.first()).toHaveAttribute("title", "Status");
});

test("relationships: typed links both ways, removal, and endpoint rules", async ({ page }) => {
  const r1 = await post("/entries", { path: folder, type: "req", title: `Req A ${id}`, fields: { priority: "low" } });
  const r2 = await post("/entries", { path: folder, type: "req", title: `Req B ${id}`, fields: { priority: "low" } });
  const t1 = await post("/entries", { path: folder, type: "tc", title: `Test A ${id}` });
  await page.goto(`/artifact/${r1.meta.guid}`);
  const rel = page.locator("#sec-relationships");
  // a requirement can only be the target of "verifies": the button is offered as incoming, by its reverse name
  await expect(rel.locator(".actions button", { hasText: "verified by" })).toContainText("←");
  await rel.locator(".actions button", { hasText: "verified by" }).click();
  await page.locator("corestone-picker input[type=search]").fill(`Test A ${id}`);
  await page.locator(".picker-results .row", { hasText: `Test A ${id}` }).click();
  await expect(rel.locator(".link-row")).toHaveCount(1);
  await expect(rel.locator(".link-row .arrow")).toHaveText("←");
  await expect(rel.locator(".link-row .type")).toHaveText("verified by");
  // a "related" link through its own button
  await rel.locator(".actions button", { hasText: "relates to" }).click();
  await page.locator("corestone-picker input[type=search]").fill(`Req B ${id}`);
  await page.locator(".picker-results .row", { hasText: `Req B ${id}` }).click();
  await expect(rel.locator(".link-row.pending-add")).toHaveCount(2);
  await expect(page.locator("[data-test=save]")).toHaveAttribute("title", /2 links added/);
  await page.locator("[data-test=save]").click();
  await expect(page.locator("[data-test=save]")).toHaveText("Saved");
  await expect(rel.locator(".link-row")).toHaveCount(2);
  await expect(rel.locator(".link-row.pending-add")).toHaveCount(0);
  await expect(rel.locator(".link-row", { hasText: "relates to" }).locator(".arrow")).toHaveText("→");
  // the other side sees it incoming; social column counts links
  await page.goto(`/artifact/${r2.meta.guid}`);
  await expect(page.locator("#sec-relationships .link-row", { hasText: "is related to" }).locator(".arrow")).toHaveText("←");
  await expect(page.locator("#sec-relationships .link-row .type")).toHaveText("is related to");
  await expect(page.locator("corestone-overview table.grid tbody tr", { hasText: `Req B ${id}` }).locator(".link-count")).toContainText("⇄ 1");
  // removing a link waits for Save too; ↺ would keep it
  await page.locator("#sec-relationships .link-row button").click();
  await expect(page.locator("#sec-relationships .link-row.pending-remove")).toHaveCount(1);
  await page.locator("[data-test=save]").click();
  await expect(page.locator("#sec-relationships .link-row")).toHaveCount(0);
  await expect(page.locator("corestone-overview table.grid tbody tr", { hasText: `Req B ${id}` }).locator(".link-count")).toContainText("⇄ 0");
  // endpoint rule violation surfaces as a toast, not a silent failure
  await page.goto(`/artifact/${t1.meta.guid}`);
  await page.locator("#sec-relationships .actions button", { hasText: "verifies" }).click();
  await page.locator("corestone-picker input[type=search]").fill(`Test A ${id}`); // a test case as target of verifies is not allowed
  await expect(page.locator(".picker-results")).toContainText("No matching"); // itself is excluded
  await page.locator("corestone-picker input[type=search]").fill(`Req A ${id}`);
  await page.locator(".picker-results .row", { hasText: `Req A ${id}` }).click();
  await expect(page.locator(".toast.error")).toContainText("already exists"); // duplicate of the first link
});

test("link detail leads with its relation; comments join the subject's history", async ({ page }) => {
  const r = await post("/entries", { path: folder, type: "req", title: `Linked req ${id}`, fields: { priority: "low" } });
  const t = await post("/entries", { path: folder, type: "tc", title: `Linked test ${id}` });
  const l = await post("/links", { type: "verifies", source: t.meta.guid, target: r.meta.guid });
  await page.goto(`/artifact/${l.meta.guid}`);
  await expect(page.locator(".quicklinks a").first()).toContainText("Relationships");
  await expect(page.locator(".sections > section").nth(0)).toHaveAttribute("id", "sec-relationships");
  await expect(page.locator(".sections > section").nth(1)).toHaveAttribute("id", "sec-fields");
  const relation = page.locator('#sec-relationships [data-test="link-relation"]');
  await expect(relation).toContainText(`Linked test ${id}`);
  await expect(relation).toContainText(`Linked req ${id}`);
  await expect(page.locator("#sec-relationships .actions button")).toHaveCount(0);
  await relation.getByRole("link", { name: `Linked req ${id}` }).click();
  await expect(page).toHaveURL(new RegExp(`/artifact/${r.meta.guid}`));
  await post("/comments", { subject: r.meta.guid, text: "history note" });
  await page.reload();
  await page.locator(".quicklinks a", { hasText: "History" }).click();
  await expect(page.locator("#sec-history .history-row", { hasText: "Comment added to" })).toHaveCount(1);
});

test("overlays: three levels, per-field origin, override and revert", async ({ page }) => {
  const base = await post("/entries", { path: folder, type: "req", title: `Base ${id}`, fields: { priority: "high", rationale: "from base", effort: 8 } });
  const mid = await post("/entries", { path: folder, type: "req", title: `Mid ${id}`, base: base.meta.guid, fields: { effort: 5 } });
  const leaf = await post("/entries", { path: folder, type: "req", title: `Leaf ${id}`, base: mid.meta.guid, fields: {} });
  await page.goto(`/artifact/${leaf.meta.guid}`);
  const ov = page.locator("#sec-overlay");
  await expect(ov.locator(".chain .node")).toHaveCount(2); // only the direct base and this entry
  await expect(ov.locator(".chain .node.self")).toContainText("this entry");
  await expect(ov).toContainText("effort: 5");
  await expect(ov).toContainText("rationale: from base");
  // inherited values are shown, locked, and name the level they come from by HID
  await expect(page.locator("[data-field=effort] .inherited")).toContainText(`inherited from base ${mid.meta.hid}`);
  await expect(page.locator("[data-field=effort] input")).toHaveValue("5");
  await expect(page.locator("[data-field=effort] input")).toBeDisabled();
  await expect(page.locator("[data-field=priority] .inherited")).toContainText(`inherited from base ${base.meta.hid}`);
  await expect(page.locator("[data-field=priority] corestone-enum")).toContainText("high");
  await expect(page.locator("[data-field=priority] .enum-readonly")).toBeVisible();
  await expect(ov).toContainText(`effort: 5 from ${mid.meta.hid}`);
  // override effort locally: unlock, edit, save
  await page.locator("[data-field=effort] [data-test=override]").click();
  await expect(page.locator("[data-field=effort] input")).toBeEnabled();
  await page.locator("[data-field=effort] input").fill("3");
  await page.locator("[data-test=save]").click();
  await expect(page.locator(".toast.success", { hasText: "Saved" })).toBeVisible();
  await expect(page.locator("[data-field=effort] .inherited")).toContainText(`overrides base ${mid.meta.hid}`);
  await expect(ov).toContainText("effort: 3");
  // revert to base drops the own value
  await page.locator("[data-field=effort] [data-test=revert]").click();
  await expect(page.locator("[data-field=effort] input")).toHaveValue("5");
  await expect(page.locator("[data-field=effort] input")).toBeDisabled();
  await page.locator("[data-test=save]").click();
  await expect(page.locator(".toast.success", { hasText: "Saved" })).toBeVisible();
  await expect(ov).toContainText("effort: 5");
  // clearing an override also reverts to the inherited value
  await page.locator("[data-field=effort] [data-test=override]").click();
  await page.locator("[data-field=effort] input").fill("");
  await expect(page.locator("[data-field=effort] .inherited")).toContainText("inherited from base");
  await expect(page.locator("[data-test=save]")).toHaveText("Saved"); // nothing changed
  // an unlocked but unsaved override can be reverted before saving
  await page.locator("[data-field=priority] [data-test=override]").click();
  await page.locator("[data-field=priority] .enum-trigger").click();
  await page.locator('[data-field=priority] .enum-option[data-value="low"]').click();
  await page.locator("[data-field=priority] [data-test=revert]").click();
  await expect(page.locator("[data-field=priority] corestone-enum")).toContainText("high");
  await expect(page.locator("[data-test=save]")).toHaveText("Saved");
  // the base lists its variants; navigating the chain works
  await ov.locator(".chain .node a").first().click();
  await expect(page.locator("corestone-detail [data-test=title]")).toHaveValue(`Mid ${id}`);
  // the middle level shows both neighbours: its base and its overlay
  await expect(ov.locator(".chain .node a", { hasText: `Base ${id}` })).toBeVisible();
  await expect(ov.locator("[data-test=overlays] .node a", { hasText: `Leaf ${id}` })).toBeVisible();
});

/** Every entry has its own workflow states; they are no part of an overlay. */
const states = { status: { state: "open" }, publication: { state: "draft" } };

test("change or remove an entry's base with a preview of the effective values", async ({ page }) => {
  const a = await post("/entries", { path: folder, type: "req", title: `Base A ${id}`, fields: { priority: "high", rationale: "from A" } });
  const b = await post("/entries", { path: folder, type: "req", title: `Base B ${id}`, fields: { priority: "low", rationale: "from B" } });
  const e = await post("/entries", { path: folder, type: "req", title: `Overlay E ${id}`, base: a.meta.guid, fields: { effort: 3 } });
  const top = await post("/entries", { path: folder, type: "req", title: `Top ${id}`, base: e.meta.guid, fields: {} });
  await page.goto(`/artifact/${e.meta.guid}`);
  const ov = page.locator("#sec-overlay");
  const preview = page.locator("[data-test=base-change]");
  const pick = async (title: string) => {
    await page.locator("[data-test=change-base]").click();
    await expect(page.locator("corestone-picker h2")).toHaveText("Change or remove the base");
    await page.locator("corestone-picker input[type=search]").fill(title);
    await page.locator(".picker-results .row", { hasText: title }).click();
  };
  // an overlay of this entry cannot become its base
  await pick(`Top ${id}`);
  await expect(preview).toContainText("cycle");
  await expect(preview.locator("[data-test=apply-base]")).toBeDisabled();
  await preview.locator("[data-test=cancel-base]").click();
  await expect(preview).toHaveCount(0);
  // the preview lists the inherited values that change; the own value stays
  await pick(`Base B ${id}`);
  const diff = preview.locator("[data-test=base-diff]");
  await expect(diff.locator("tr[data-field=priority]")).toContainText(`high from ${a.meta.hid}`);
  await expect(diff.locator("tr[data-field=priority]")).toContainText(`low from ${b.meta.hid}`);
  await expect(diff.locator("tr[data-field=rationale]")).toContainText("from B");
  await expect(diff.locator("tr[data-field=effort]")).toHaveCount(0);
  // the comparison is dragged taller at its bottom edge and keeps that height
  const wrap = preview.locator("[data-test=base-diff-wrap]");
  await preview.locator("[data-test=baseDiff-resize]").scrollIntoViewIfNeeded();
  await page.mouse.wheel(0, 200); // room below the grip to drag into
  const box = (await wrap.boundingBox())!;
  const grip = (await preview.locator("[data-test=baseDiff-resize]").boundingBox())!;
  await page.mouse.move(grip.x + grip.width / 2, grip.y + grip.height / 2);
  await page.mouse.down();
  await page.mouse.move(grip.x + grip.width / 2, grip.y + grip.height / 2 + 120, { steps: 5 });
  await page.mouse.up();
  const tall = (await wrap.boundingBox())!.height;
  expect(tall).toBeGreaterThan(box.height + 80);
  await preview.locator("[data-test=cancel-base]").click();
  await pick(`Base B ${id}`);
  await expect.poll(async () => Math.round((await wrap.boundingBox())!.height)).toBe(Math.round(tall));
  await expect(preview).toContainText("1 value set in this entry stays");
  await expect(preview).toContainText("Its overlay inherits the new values too");
  await preview.locator("[data-test=apply-base]").click();
  await expect(preview).toHaveCount(0);
  await expect(page.locator("[data-field=priority] .inherited")).toContainText(`inherited from base ${b.meta.hid}`);
  await expect(ov.locator(".chain .node").first()).toContainText(b.meta.hid!);
  expect((await get<{ meta: { base?: string } }>(`/artifacts/${e.meta.guid}`)).meta.base).toBe(b.meta.guid);
  // removing the base (from the picker) keeps the values by default: nothing changes, the values move into the entry
  await page.locator("[data-test=change-base]").click();
  await expect(page.locator("[data-test=remove-base]")).toHaveText(`✕Remove base ${b.meta.hid}`);
  await page.locator("[data-test=remove-base]").click();
  await expect(page.locator("corestone-picker")).toHaveCount(0);
  await expect(preview.locator("[data-test=keep-values]")).toBeChecked();
  await expect(preview.locator("[data-test=base-no-change]")).toBeVisible();
  // without keeping them, the inherited values would disappear
  await preview.locator("[data-test=keep-values]").uncheck();
  await expect(preview.locator("[data-test=base-diff] tr[data-field=priority]")).toContainText(`low from ${b.meta.hid}`);
  await preview.locator("[data-test=keep-values]").check();
  await preview.locator("[data-test=apply-base]").click();
  await expect(preview).toHaveCount(0);
  await expect(page.locator("[data-field=priority] .inherited")).toHaveCount(0);
  const after = await get<{ meta: { base?: string }; data: { fields: Record<string, unknown> } }>(`/artifacts/${e.meta.guid}`);
  expect(after.meta.base).toBeFalsy();
  expect(after.data.fields).toEqual({ effort: 3, priority: "low", rationale: "from B", ...states });
  // the overlay of this entry stays attached
  expect((await get<{ meta: { base?: string } }>(`/artifacts/${top.meta.guid}`)).meta.base).toBe(e.meta.guid);
  // without a base, the button offers to inherit from an entry, and the picker has nothing to remove
  await expect(page.locator("[data-test=change-base]")).toHaveText("Inherit from…");
  await page.locator("[data-test=change-base]").click();
  await expect(page.locator("corestone-picker h2")).toHaveText("Choose or create a base");
  await expect(page.locator("[data-test=remove-base]")).toHaveCount(0);
});

test("the picker queries with the builder: locked criteria say why, no fields that need a picker, keys by focus", async ({ page }) => {
  await post("/entries", { path: folder, type: "req", title: `Pick high ${id}`, fields: { priority: "high" } });
  await post("/entries", { path: folder, type: "req", title: `Pick low ${id}`, fields: { priority: "low" } });
  await post("/entries", { path: folder, type: "tc", title: `Pick test ${id}` });
  const e = await post("/entries", { path: folder, type: "req", title: `Pick for ${id}`, fields: { priority: "low" } });
  await page.goto(`/artifact/${e.meta.guid}`);
  await page.locator("[data-test=change-base]").click();
  const picker = page.locator("corestone-picker");
  const rows = picker.locator(".picker-results .row");
  // the base must be an entry of the same type: two locked criteria, explained on mouseover
  const locked = picker.locator("[data-test=query-locked]");
  await expect(locked).toHaveText(["Entries", "Type: Requirement"]);
  await expect(locked.first()).toHaveAttribute("title", "A base is an entry of the same type");
  await expect(locked.locator("button")).toHaveCount(0);
  // the query field has the keyboard; words search as before
  await expect(picker.locator("input[data-test=search]")).toBeFocused();
  await picker.locator("input[data-test=search]").fill(`Pick ${id}`);
  await expect(rows).toHaveCount(2); // the test case and the entry itself are not offered
  // the fields of the type, but none that would open a picker again, and no type (it is locked)
  await picker.locator("[data-test=query-add]").click();
  const fields = picker.locator("[data-test=query-fields]");
  await expect(fields.locator(".mi[data-field=priority]")).toBeVisible();
  await expect(fields.locator(".mi[data-field=base], .mi[data-field='~base'], .mi[data-field=type]")).toHaveCount(0);
  // Escape closes the list, not the picker
  await page.keyboard.press("Escape");
  await expect(fields).toBeHidden();
  await expect(picker).toBeVisible();
  // a criterion joins the words
  await picker.locator("[data-test=query-add]").click();
  await fields.locator(".mi[data-field=priority]").click();
  await picker.locator("[data-test=query-editor] .enum-option[data-value=high]").click();
  await picker.locator("[data-test=query-apply]").click();
  await expect(rows).toHaveCount(1);
  await expect(rows).toContainText(`Pick high ${id}`);
  // the overview's table: columns sort and resize, and the picker keeps its own layout
  const th = (col: string) => picker.locator(`th[data-col="${col}"]`);
  await th("$title").locator(".th-sort").click();
  await expect(th("$title")).toHaveAttribute("aria-sort", "ascending");
  const width = async () => (await th("$type").boundingBox())!.width;
  const before = await width();
  const edge = (await th("$type").locator(".col-resize").boundingBox())!;
  await page.mouse.move(edge.x + 3, edge.y + edge.height / 2);
  await page.mouse.down();
  await page.mouse.move(edge.x + 63, edge.y + edge.height / 2, { steps: 5 });
  await page.mouse.up();
  expect(await width()).toBeCloseTo(before + 60, -1);
  const kept = await page.evaluate(() => JSON.parse(localStorage.getItem("corestone.picker.table") ?? "{}"));
  expect(kept.layout.sort[0]).toEqual({ col: "$title", dir: "asc" });
  expect(kept.layout.widths.$type).toBeGreaterThan(before + 40);
  // a right click on a header: the columns dialog above the picker, with the fields of its types; Escape closes only the dialog
  await th("$hid").click({ button: "right" });
  await page.locator(".header-menu [data-test=col-dialog]").click();
  const cd = page.locator("[data-test=columns-dialog]");
  await cd.locator('.cd-cols li[data-col="priority"] input').check();
  await cd.locator("[data-test=cd-ok]").click();
  await expect(th("priority")).toHaveCount(1);
  await expect(rows.first()).toContainText("high");
  await th("$hid").click({ button: "right" });
  await page.locator(".header-menu [data-test=col-dialog]").click();
  await page.keyboard.press("Escape");
  await expect(cd).toHaveCount(0);
  await expect(picker).toBeVisible();
  // the list takes the keyboard once it has the focus: Enter picks
  await picker.locator(".picker-results").focus();
  await page.keyboard.press("Enter");
  await expect(picker).toHaveCount(0);
  await expect(page.locator("[data-test=base-change]")).toContainText(`Change the base to Pick high ${id}`);
});

test("create a new base from an entry's own fields, as a level of its own or below an existing base", async ({ page }) => {
  const a = await post("/entries", { path: folder, type: "req", title: `Under A ${id}`, fields: { priority: "high", rationale: "from A" } });
  const e = await post("/entries", { path: folder, type: "req", title: `Under E ${id}`, base: a.meta.guid, fields: { priority: "low", effort: 3 } });
  await page.goto(`/artifact/${e.meta.guid}`);
  const form = page.locator("[data-test=underlay]");
  // the picker offers it next to removing the base, marked green and red
  await page.locator("[data-test=change-base]").click();
  await expect(page.locator("[data-test=create-base]")).toHaveClass(/\badd\b/);
  await expect(page.locator("[data-test=remove-base]")).toHaveClass(/\bremove\b/);
  await page.locator("[data-test=create-base]").click();
  await expect(page.locator("corestone-picker")).toHaveCount(0);
  // all own fields are offered and checked; with a base, none is forced
  await expect(form.locator("[data-test=underlay-title]")).toHaveValue(`Under E ${id}`);
  await expect(form.locator("label[data-field=priority] input")).toBeChecked();
  await expect(form.locator("label[data-field=effort] input")).toBeEnabled();
  await expect(form.locator("[data-test=underlay-chain]")).toHaveText(new RegExp(`${a.meta.hid}\\s*→ overlaid by\\s*new base\\s*→ overlaid by\\s*this entry`));
  await form.locator("label[data-field=effort] input").uncheck();
  await form.locator("[data-test=underlay-title]").fill(`Middle ${id}`);
  await form.locator("[data-test=apply-underlay]").click();
  await expect(form).toHaveCount(0);
  // the moved value is now inherited from the new middle level; the effective value is unchanged
  await expect(page.locator("[data-field=priority] .inherited")).toContainText("inherited from base");
  await expect(page.locator("[data-field=priority] corestone-enum")).toContainText("low");
  const entry = await get<{ meta: { base: string }; data: { fields: Record<string, unknown> } }>(`/artifacts/${e.meta.guid}`);
  expect(entry.data.fields).toEqual({ effort: 3, ...states });
  const mid = await get<{ meta: { title: string; base: string; hid: string }; data: { fields: Record<string, unknown> } }>(`/artifacts/${entry.meta.base}`);
  expect(mid.meta.title).toBe(`Middle ${id}`);
  expect(mid.meta.base).toBe(a.meta.guid);
  expect(mid.data.fields).toEqual({ priority: "low", ...states });
  await expect(page.locator("#sec-overlay .chain .node").first()).toContainText(mid.meta.hid);

  // without a base, required fields must move with it
  const solo = await post("/entries", { path: folder, type: "req", title: `Solo ${id}`, fields: { priority: "high", effort: 2 } });
  await page.goto(`/artifact/${solo.meta.guid}`);
  await page.locator("[data-test=change-base]").click();
  await expect(page.locator("corestone-picker h2")).toHaveText("Choose or create a base");
  await page.locator("[data-test=create-base]").click();
  await expect(form.locator("label[data-field=priority] input")).toBeChecked();
  await expect(form.locator("label[data-field=priority] input")).toBeDisabled();
  await expect(form.locator("label[data-field=priority]")).toContainText("required");
  await form.locator("label[data-field=effort] input").uncheck();
  await form.locator("[data-test=apply-underlay]").click();
  await expect(form).toHaveCount(0);
  const soloAfter = await get<{ meta: { base: string }; data: { fields: Record<string, unknown> } }>(`/artifacts/${solo.meta.guid}`);
  expect(soloAfter.data.fields).toEqual({ effort: 2, ...states });
  const soloBase = await get<{ meta: { title: string; base?: string }; data: { fields: Record<string, unknown> } }>(`/artifacts/${soloAfter.meta.base}`);
  expect(soloBase.meta.title).toBe(`Solo ${id}`);
  expect(soloBase.meta.base).toBeFalsy();
  expect(soloBase.data.fields).toEqual({ priority: "high", ...states });
});

test("HID rename keeps history and lookup; move keeps identity", async ({ page }) => {
  const e = await post("/entries", { path: folder, type: "req", title: "Renamed", fields: { priority: "low" } });
  const oldHid = e.meta.hid!;
  await page.goto(`/artifact/${e.meta.guid}`);
  await page.locator("[data-test=hid]").fill(`${prefix}-9000`);
  await page.locator("[data-test=save]").click();
  await expect(page.locator(".toast.success", { hasText: "Saved" })).toBeVisible();
  await expect(page.locator("[data-test=hid]")).toHaveValue(`${prefix}-9000`);
  await page.locator(".quicklinks a", { hasText: "History" }).click();
  await expect(page.locator("#sec-history .history-row", { hasText: `renamed to ${prefix}-9000` })).toHaveCount(1);
  const lookup = await get<{ records: { guid: string; current: boolean }[] }>(`/repository/hids/${oldHid}`);
  expect(lookup.records[0].guid).toBe(e.meta.guid);
  expect(lookup.records[0].current).toBe(false);
  // a duplicate HID is refused with the owner named
  const other = await post("/entries", { path: folder, type: "req", title: "Other", fields: { priority: "low" } });
  await page.goto(`/artifact/${other.meta.guid}`);
  await page.locator("[data-test=hid]").fill(`${prefix}-9000`);
  await page.locator("[data-test=save]").click();
  await expect(page.locator(".notice.error")).toContainText("already used");
  // move through the prompt: folder tree and breadcrumbs follow, identity stays
  await page.locator("[data-test=actions]").click();
  await page.locator(".detail-head button", { hasText: "Move" }).click();
  await answerPrompt(page, `${folder}/moved`);
  await expect(page.locator(".toast.success")).toContainText("Moved");
  await expect(page.locator(".dh-crumbs a").last()).toHaveText("moved");
  await expect(page.locator(".tree .row[data-folder='" + folder + "/moved']")).toBeVisible();
  await expect(page.locator("header .crumbs")).toContainText("moved");
  await expect(page).toHaveURL(new RegExp(`artifact/${other.meta.guid}`));
});

test("folder move from the toolbar relocates the subtree", async ({ page }) => {
  await post("/entries", { path: `${folder}/old/deep`, type: "req", title: `Deep one ${id}`, fields: { priority: "low" } });
  await page.goto(`/folder/${folder}/old`);
  await page.locator("[data-test=move-folder]").click();
  await answerPrompt(page, `${folder}/new`);
  await expect(page.locator(".toast.success")).toContainText("Moved");
  await expect(page).toHaveURL(new RegExp(`/folder/${folder}/new`));
  await expect(page.locator(".tree .row[data-folder='" + folder + "/new/deep']")).toBeVisible();
  await page.locator("[data-test=subtree]").check();
  await expect(page.locator("corestone-overview table.grid tbody tr", { hasText: `Deep one ${id}` })).toHaveCount(1);
  const search = await get<{ total: number }>(`/repository/search?path=${folder}/old&subtree=1`);
  expect(search.total).toBe(0);
});

test("delete asks for confirmation and can be cancelled", async ({ page }) => {
  const e = await post("/entries", { path: folder, type: "req", title: `Keep me ${id}`, fields: { priority: "low" } });
  await page.goto(`/artifact/${e.meta.guid}`);
  await page.locator("[data-test=actions]").click();
  await page.locator("[data-test=delete]").click();
  await expect(page.locator(".dialog")).toContainText("Delete");
  await page.locator(".dialog [data-test=dialog-close]").click();
  await expect(page.locator(".dialog")).toHaveCount(0);
  await expect(page.locator("corestone-detail [data-test=title]")).toHaveValue(`Keep me ${id}`);
  await page.locator("[data-test=actions]").click();
  await page.locator("[data-test=delete]").click();
  await page.keyboard.press("Escape");
  await expect(page.locator(".dialog")).toHaveCount(0);
  const still = await fetch(`${api}/entries/${e.meta.guid}`);
  expect(still.status).toBe(200);
});
