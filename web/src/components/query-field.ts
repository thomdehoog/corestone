// The query field of the overview: criteria built with "+", and beside them
// always a text to type words or a query into. A criterion is a button that
// opens its editor, with NOT to switch on and off and the operator between two
// criteria to choose. What runs is the criteria AND the typed text.
import { html, nothing, render, type PropertyValues } from "lit";
import { LightElement, Overlay, buildMenu, errorText, prefs } from "@corestone/ui";
import { customElement, property, state } from "lit/decorators.js";
import type { EnumOption, Kind, QueryWarning, Schema } from "./types";
import { markIcon } from "./icons";
import { hidLabel, kindLabel } from "./artifact";
import { BUILTINS, FIELDS, GROUPS, builtinsOf, fieldGroup, type Builtin } from "./builtins";
import "./enum-control";
import { COMPARES, JOINS, clauseLabel, combine, kindOf, toText, type Clause, type Compare, type Input, type Join, type QueryField, type QuerySource, type Value } from "./query-model";

/** The groups of fields closed in the lists of fields, for the session (all lists share them). */
const GROUPS_CLOSED = "corestone.query.groups.closed";

const INPUT: Record<string, Input> = {
  enum: "enum", workflow: "enum", boolean: "bool", integer: "number", float: "number", currency: "number",
  date: "date", datetime: "date", reference: "artifact", references: "artifact", attachment: "empty", json: "empty",
};

/**
 * The fields a query can name here: the general ones of the kind shown and the
 * fields of its types (of the one type given). Entries and documents share
 * theirs; a link is asked for by its ends and its role, a comment by what it is
 * on. An end opens a query on the artifact there, with the fields of entries
 * and documents but none that would need a picker.
 */
export function queryFields(schemas: Schema[], folder: string, type: string, source: QuerySource, kind: Kind | "" = ""): QueryField[] {
  const general = (id: string, name: string, input: Input, more: Partial<QueryField> = {}): QueryField => ({ id, name, input, group: "General", ...more });
  // a built-in field under its group (builtins.ts)
  const builtin = (def: Builtin, input: Input, more: Partial<QueryField> = {}) => general(def.query ?? def.name, def.label, input, { group: def.group, ...more });
  const kinds: Kind[] = kind === "link" || kind === "comment" ? [kind] : ["entry", "document"];
  const own = schemas.filter((s) => kinds.includes(s.kind));
  const types = own.map((s) => ({ value: s.type, label: s.displayName ?? s.type }));
  // the artifact at an end: of any kind (a comment may be on a link, a reply on a comment), asked
  // for with the fields of entries and documents, without a picker
  // fields follow the kind asked for there; an end of a link there opens one level deeper
  const end = (def: Builtin) => builtin(def, "query", { fields: (k) => [
    general("kind", BUILTINS.kind.label, "enum", { options: (["entry", "document", "link", "comment"] as Kind[]).map((k) => ({ value: k, label: kindLabel[k] })) }),
    ...queryFields(schemas, folder, "", source, k).filter((f) => f.input !== "artifact"),
  ] });
  // the built-in names of the kind that can be asked for (one list with the table columns, builtins.ts)
  const out: QueryField[] = builtinsOf(kind).flatMap((def): QueryField[] => {
    if (def === FIELDS || !def.input) return [];
    switch (def.name) {
      case "kind": return []; // a table shows one kind (or entries and documents); asked for at an end only
      case "type": return type || (kind === "comment" && own.length < 2) ? [] : [builtin(def, "enum", { options: types })];
      case "source": case "target": case "subject": return [end(def)];
      case "base": return [builtin(def, "artifact", { picker: { title: "Based on: choose the base", kinds: ["entry"], query: "NOT ~base:NULL", why: "Only entries that another entry is based on" } })];
      case "base_of": return [builtin(def, "artifact", { picker: { title: "Base of: choose an entry that has a base", kinds: ["entry"], query: "NOT base:NULL", why: "Only entries that have a base" } })];
      default: return [builtin(def, def.input)];
    }
  });
  const taken = new Set(out.map((f) => f.id).concat("type", "kind", "guid", "valid", "source", "target", "subject"));
  for (const s of own) {
    if (type && s.type !== type) continue;
    for (const f of s.fields ?? []) {
      if (taken.has(f.id)) continue;
      taken.add(f.id);
      const field: QueryField = { id: f.id, name: f.name || f.id, input: INPUT[f.type] ?? "text", group: fieldGroup(f.id, own, !kind) };
      if (f.type === "enum" && f.source) {
        // a dynamic enumeration is written as the chosen artifact's HID
        field.load = () => source.enumOptions(s.type, f.id, folder).then((r) => r.map((o) => ({ value: o.hid ?? o.guid, label: hidLabel(o) })));
      } else if (f.type === "enum") {
        field.options = f.options ?? [];
      } else if (f.type === "workflow") {
        field.load = () => source.workflowStates(f.workflow ?? "", s.type, folder);
      } else if (field.input === "artifact") {
        field.picker = { title: `${field.name}: choose`, kinds: ["entry", "document"], types: f.targetTypes, why: `${field.name} can only refer to these types` };
      }
      out.push(field);
    }
  }
  return out;
}

type Open =
  | { kind: "fields" }
  | { kind: "join"; index: number }
  | { kind: "editor"; field: QueryField; index: number | null };

/** A criterion that is set and cannot be changed here; its title says why. */
export interface LockedCriterion { label: string; title: string }

/** The criteria used last, newest first; pinned ones are never forgotten. */
const REMEMBERED = 15;
interface Remembered { clause: Clause; pinned: boolean }
/** What makes two criteria the same: field, NOT and value, not the operator in front. */
const sameAs = (c: Clause) => toText([{ ...c, join: "AND" }]);

@customElement("corestone-query-field")
export class QueryFieldElement extends LightElement {
  /** The query that runs (the route's). */
  @property() value = "";
  @property({ attribute: false }) fields: QueryField[] = [];
  /** Where its data comes from. */
  @property({ attribute: false }) source!: QuerySource;
  /** The folder of the view: where the icons of enumeration values are looked up. */
  @property() folder = "";
  /** Where the criteria of the query that runs are kept, so a reload shows them again; none: they are not kept. */
  @property() keepKey = "corestone.query";
  /** Where the criteria used last are remembered. */
  @property() historyKey = "corestone.query.history";
  @property() placeholder = "Search or query: priority:high";
  /** Criteria shown before the query, which always apply and cannot be changed or removed. */
  @property({ attribute: false }) locked: LockedCriterion[] = [];
  /** The criteria the value was built from, when they are known (the query of an end being edited again). */
  @property({ attribute: false }) builtFrom: { clauses: Clause[]; typed: string } | null = null;

  @state() private text = "";
  @state() private clauses: Clause[] = [];
  @state() private error = "";
  @state() private warnings: QueryWarning[] = [];
  @state() private open: Open | null = null;
  /** What is typed to find a field in the list. */
  @state() private find = "";
  @state() private history: Remembered[] = [];
  // the editor's draft
  @state() private options: EnumOption[] | null = null;
  @state() private draft: { not: boolean; empty: boolean; text: string; values: Set<string>; compare: Compare; a: string; b: string;
    query: { text: string; clauses: Clause[] | null; typed: string } } = this.blank();
  /** The fields of the artifact at an end, while its query is edited. */
  private endFields: QueryField[] = [];
  private timer = 0;
  private checks = 0;
  private checked: string | null = null;

  private blank() { return { not: false, empty: false, text: "", values: new Set<string>(), compare: "=" as Compare, a: "", b: "", query: { text: "", clauses: null as Clause[] | null, typed: "" } }; }

  override connectedCallback() {
    super.connectedCallback();
    this.loadHistory();
  }

  private loadHistory() {
    const kept = prefs.json<Remembered[]>(this.historyKey, []);
    this.history = Array.isArray(kept) ? kept.filter((h) => h?.clause?.field && h.clause.value) : [];
  }

  private keep(history: Remembered[]) {
    // the pinned ones stay; of the others the newest fifteen
    let free = REMEMBERED;
    this.history = history.filter((h) => h.pinned || free-- > 0);
    prefs.setJson(this.historyKey, this.history);
  }

  private remember(clause: Clause) {
    const key = sameAs(clause);
    const old = this.history.find((h) => sameAs(h.clause) === key);
    this.keep([{ clause: { ...clause, join: "AND" }, pinned: !!old?.pinned }, ...this.history.filter((h) => h !== old)]);
  }
  override disconnectedCallback() {
    this.overlay?.close();
    window.clearTimeout(this.timer);
    super.disconnectedCallback();
  }

  // --- what opens below the field: one panel (the fields with the history, or a criterion's
  // editor) and the menu of operators, both panels of one overlay of @corestone/ui

  private overlay?: Overlay;
  private panel!: HTMLElement;
  private menu!: HTMLElement;
  /** The control a panel opens below. */
  private anchor: HTMLElement | null = null;
  private opening = false;
  /** The built list of fields, kept while it holds the same fields: its items keep the focus. */
  private fieldMenu: { key: string; items: HTMLElement[] } | null = null;

  private show(open: Open, anchor: HTMLElement | null) {
    this.anchor = anchor ?? this.anchor;
    this.open = open;
  }

  override updated() {
    if (!this.overlay) {
      this.overlay = new Overlay({
        root: this,
        onClose: () => { if (!this.opening && this.open) this.open = null; },
        onEscape: () => this.querySelector<HTMLElement>("[data-test=query-add]")?.focus(),
      });
      this.panel = this.overlay.panel("ui-pop qb-pop", "dialog", "Criterion");
      this.menu = this.overlay.panel("ui-pop ui-menu", "menu", "Operator");
    }
    const o = this.open;
    if (!o) {
      if (this.overlay.isOpen) this.overlay.close();
      return;
    }
    const target = o.kind === "join" ? this.menu : this.panel;
    if (o.kind === "join") {
      const items = buildMenu(JOINS.map((j) => ({
        label: j, checked: this.clauses[o.index]?.join === j, test: "query-join-" + j.toLowerCase(),
        run: () => this.built(this.clauses.map((c, i) => (i === o.index ? { ...c, join: j as Join } : c))),
      })));
      this.menu.replaceChildren(...items);
    } else {
      this.panel.classList.toggle("qb-two", o.kind === "fields");
      // the query of an end has menus of its own, which hang out of the panel
      this.panel.classList.toggle("qb-has-end", o.kind === "editor" && o.field.input === "query");
      render(o.kind === "editor" ? this.editor(o.field) : this.fieldList(), this.panel);
    }
    if (target.hidden) {
      this.opening = true;
      this.overlay.openBelow(target, this.anchor?.isConnected ? this.anchor : this);
      this.opening = false;
      if (o.kind === "join") (this.menu.querySelector("[aria-checked=true]") as HTMLElement | null)?.focus();
    }
  }

  override willUpdate(changed: PropertyValues) {
    // another kind shown: its own criteria used last
    if (changed.has("historyKey") && changed.get("historyKey") !== undefined) this.loadHistory();
    if (!changed.has("value")) return;
    if (this.clauses.length && this.query() === this.value) return; // our own query came back
    // the criteria of a built query survive a reload; any other text is text
    const kept = this.builtFrom ? { text: combine(this.builtFrom.clauses, this.builtFrom.typed), ...this.builtFrom }
      : this.keepKey ? prefs.json<{ text: string; clauses: Clause[]; typed?: string } | null>(this.keepKey, null) : null;
    const restore = !!this.value && kept?.text === this.value && Array.isArray(kept.clauses) && kept.clauses.length > 0;
    this.clauses = restore ? kept!.clauses : [];
    const typed = restore ? kept!.typed ?? "" : this.value;
    if (this.text !== typed || this.clauses.length) this.text = typed; // never wipe text being typed
    if (this.value !== this.checked) void this.check(this.value);
  }

  /** Have the server read the query: its problems show below the field. False if it cannot be read. */
  private async check(text: string): Promise<boolean | null> {
    const check = ++this.checks;
    let error = "";
    let warnings: QueryWarning[] = [];
    if (text.trim()) {
      try {
        warnings = await this.source.check(text);
      } catch (e) {
        error = errorText(e);
      }
    }
    if (check !== this.checks) return null; // changed meanwhile
    this.checked = text;
    this.error = error;
    this.warnings = warnings;
    return !error;
  }

  /** The query that runs: the criteria and the typed text. */
  private query(): string { return combine(this.clauses, this.text); }

  /** Run the query once it can be read; a half-typed one leaves the table as it is. */
  private async run(replace: boolean) {
    window.clearTimeout(this.timer);
    const text = this.query();
    if (!(await this.check(text))) return;
    // the criteria are kept with the text that runs, so a reload finds them for the query it shows
    const clauses = this.clauses.length ? this.clauses : null;
    const typed = this.text.trim();
    if (clauses) this.keepCriteria({ text, clauses, typed });
    this.dispatchEvent(new CustomEvent("query-change", { detail: { text, replace, clauses, typed } }));
  }

  /** Keep the criteria of the query that runs, where they are kept. */
  private keepCriteria(kept: { text: string; clauses: Clause[]; typed: string } | null) {
    if (this.keepKey) prefs.setJson(this.keepKey, kept);
  }

  /** The criteria changed: run them with the typed text. */
  private built(clauses: Clause[]) {
    this.clauses = clauses;
    if (!clauses.length) this.keepCriteria(null);
    this.open = null;
    void this.run(false);
  }

  private asText = () => {
    this.text = this.query();
    this.clauses = [];
    this.keepCriteria(null);
    void this.updateComplete.then(() => this.querySelector<HTMLInputElement>("[data-test=search]")?.focus());
  };

  // --- the editor of one criterion

  private edit(field: QueryField, index: number | null, anchor: HTMLElement | null = null) {
    const d = this.blank();
    const v = index === null ? null : this.clauses[index].value;
    d.not = index !== null && this.clauses[index].not;
    if (v?.kind === "empty") d.empty = true;
    else if (v?.kind === "text") d.text = v.text;
    else if (v?.kind === "enum") d.values = new Set(v.values.map((o) => o.value));
    else if (v?.kind === "bool") d.values = new Set([String(v.value)]);
    else if (v?.kind === "range") { d.compare = v.compare; d.a = v.a; d.b = v.b; }
    else if (v?.kind === "query") d.query = { text: v.text, clauses: v.clauses, typed: v.typed ?? "" };
    this.draft = d;
    this.endFields = field.input === "query" ? field.fields?.(kindOf(d.query.clauses)) ?? [] : [];
    this.options = field.options ?? null;
    this.show({ kind: "editor", field, index }, anchor);
    if (field.input === "enum" && !field.options && field.load) {
      field.load().then((o) => { if (this.open?.kind === "editor" && this.open.field === field) this.options = o; },
        (e) => { this.options = []; this.source.failed(e); });
    }
    void this.updateComplete.then(() => {
      (this.querySelector<HTMLElement>(".qb-editor .enum-search input") ?? this.querySelector<HTMLElement>(".qb-editor :is(input, select, button):not(.qb-not)"))?.focus();
    });
  }

  /** The field of a criterion, as offered here; a field that is gone keeps what the criterion knows. */
  private fieldOf(c: Clause): QueryField {
    return this.fields.find((f) => f.id === c.field.id) ?? { ...c.field, group: "Field" };
  }

  private draftValue(field: QueryField): Value | null {
    const d = this.draft;
    if (d.empty || field.input === "empty") return { kind: "empty" };
    switch (field.input) {
      case "text": return d.text.trim() ? { kind: "text", text: d.text.trim() } : null;
      case "enum": {
        const values = (this.options ?? []).filter((o) => d.values.has(o.value)).map((o) => ({ value: o.value, label: o.label ?? o.value }));
        return values.length ? { kind: "enum", values } : null;
      }
      case "number": case "date":
        if (!d.a.trim() || (d.compare === "between" && !d.b.trim())) return null;
        return { kind: "range", compare: d.compare, a: d.a.trim(), b: d.compare === "between" ? d.b.trim() : "" };
      case "query": return d.query.text.trim() ? { kind: "query", text: d.query.text.trim(), clauses: d.query.clauses, ...(d.query.clauses && d.query.typed ? { typed: d.query.typed } : {}) } : null;
    }
    return null;
  }

  private apply(value: Value | null, target = this.open) {
    if (target?.kind !== "editor" || !value) return;
    const { field, index } = target;
    const clause: Clause = index === null
      ? { field: { id: field.id, name: field.name, input: field.input }, not: this.draft.not, join: "AND", value }
      : { ...this.clauses[index], not: this.draft.not, value };
    this.remember(clause);
    this.place(clause, index);
  }

  /** Put a criterion into the query: in place of the one at index, or as a new one at the end. */
  private place(clause: Clause, index: number | null) {
    // (typed text stays where it is, beside the criteria)
    this.built(index === null ? [...this.clauses, clause] : this.clauses.map((c, i) => (i === index ? clause : c)));
  }

  private pick(field: QueryField) {
    const p = field.picker;
    if (!p) return;
    const target = this.open; // the picker is a dialog of its own: a click in it closes this editor
    void this.source.pick(p).then((s) => { if (s) this.apply({ kind: "artifact", id: s.hid ?? s.guid, label: s.hid ?? s.title ?? s.guid }, target); });
  }

  private editor(field: QueryField) {
    const d = this.draft;
    const set = (patch: Partial<typeof d>) => { this.draft = { ...d, ...patch }; };
    const value = this.draftValue(field);
    // (Enter in the query of an end runs that query; Add takes it)
    const onKey = (e: KeyboardEvent) => { if (e.key === "Enter" && !(e.target instanceof HTMLButtonElement) && !(e.target as Element).closest("corestone-enum, .qb-nested")) { e.preventDefault(); this.apply(this.draftValue(field)); } };
    const input = (key: "a" | "b", label: string) => field.input === "number"
      ? html`<input type="number" step="any" aria-label=${label} data-test="query-value" .value=${d[key]} @input=${(e: Event) => set({ [key]: (e.target as HTMLInputElement).value })} />`
      : html`<span class="qb-date"><input type="text" aria-label=${label} data-test="query-value" placeholder="2026-11-17, 2026-11 or 2026" .value=${d[key]} @input=${(e: Event) => set({ [key]: (e.target as HTMLInputElement).value })} />
          <button class="btn sm qb-cal" type="button" data-test="query-calendar" title="Pick a day" aria-label="${label}: pick a day"
            @click=${(e: Event) => {
              // the browser's own date picker, opened from a button that looks the same everywhere
              const day = (e.currentTarget as HTMLElement).nextElementSibling as HTMLInputElement;
              try { day.showPicker(); } catch { day.focus(); }
            }}>${markIcon("calendar")}</button>
          <input type="date" class="qb-day" tabindex="-1" aria-hidden="true" .value=${/^\d{4}-\d\d-\d\d$/.test(d[key]) ? d[key] : ""} @change=${(e: Event) => set({ [key]: (e.target as HTMLInputElement).value })} /></span>`;
    let body;
    switch (field.input) {
      case "text":
        body = html`<input type="text" data-test="query-value" aria-label=${field.name} placeholder=${field.id ? "Text or words" : "Words in title, ID or text"} .value=${d.text} ?disabled=${d.empty}
          @input=${(e: Event) => set({ text: (e.target as HTMLInputElement).value })} />`;
        break;
      case "enum":
        body = this.options === null ? html`<div class="muted small">Loading…</div>` : !this.options.length ? html`<div class="muted small">No values.</div>`
          : html`<corestone-enum multiple expanded .options=${this.options} .value=${[...d.values]} .folder=${this.folder} .label=${field.name}
              @enum-change=${(e: CustomEvent<string[] | null>) => set({ values: new Set(e.detail ?? []), empty: false })}></corestone-enum>`;
        break;
      case "bool":
        body = html`<div class="qb-row">${[true, false].map((b) => html`<button class="btn sm" data-test=${b ? "query-yes" : "query-no"} @click=${() => this.apply({ kind: "bool", value: b })}>${b ? "Yes" : "No"}</button>`)}</div>`;
        break;
      case "number": case "date":
        body = html`<div class="qb-row"><select aria-label="Comparison" data-test="query-compare" ?disabled=${d.empty} @change=${(e: Event) => set({ compare: (e.target as HTMLSelectElement).value as Compare })}>
            ${COMPARES.map(([c, name]) => html`<option value=${c} ?selected=${c === d.compare}>${name}</option>`)}</select>
          ${input("a", d.compare === "between" ? "From" : "Value")}${d.compare === "between" ? html`<span class="muted">and</span>${input("b", "To")}` : nothing}</div>`;
        break;
      case "artifact":
        body = html`<div class="qb-row"><button class="btn sm" data-test="query-pick" @click=${() => this.pick(field)}>Choose…</button></div>`;
        break;
      case "query":
        // the artifact at the end matches a query of its own, built the same way
        body = html`<div class="muted small">The artifact there matches:</div>
          <corestone-query-field class="qb-nested" data-test="query-end" keepKey="" historyKey="corestone.query.ends.history" placeholder="Search or query: type:req"
            .value=${d.query.text} .builtFrom=${d.query.clauses ? { clauses: d.query.clauses, typed: d.query.typed } : null} .folder=${this.folder} .fields=${this.endFields} .source=${this.source}
            @query-change=${(e: CustomEvent<{ text: string; clauses: Clause[] | null; typed: string }>) => {
              e.stopPropagation();
              // the fields follow the kind asked for
              const kind = kindOf(e.detail.clauses);
              if (kind !== kindOf(d.query.clauses)) this.endFields = field.fields?.(kind) ?? [];
              set({ query: { text: e.detail.text, clauses: e.detail.clauses, typed: e.detail.typed } });
            }}></corestone-query-field>`;
        break;
      default:
        body = nothing;
    }
    const canBeEmpty = !!field.id && field.input !== "bool" && field.input !== "empty" && field.input !== "query";
    return html`<div class="qb-editor" data-test="query-editor" @keydown=${onKey}>
      <div class="qb-row qb-head"><span class="qb-title">${field.name}</span>
        <button class="qb-not standalone ${d.not ? "on" : ""}" data-test="query-editor-not" aria-pressed=${d.not ? "true" : "false"}
          title=${d.not ? "Not: switched on. The criterion finds what does not match." : "Not: switched off"} @click=${() => set({ not: !d.not })}>NOT</button></div>
      ${body}
      ${canBeEmpty ? html`<label class="qb-option"><input type="checkbox" data-test="query-empty" .checked=${d.empty} @change=${(e: Event) => set({ empty: (e.target as HTMLInputElement).checked })} />is empty</label>` : nothing}
      ${field.input === "empty" ? html`<div class="muted small">This field can only be asked for being empty.</div>` : nothing}
      ${field.input === "bool" || (field.input === "artifact" && !d.empty) ? nothing
        : html`<div class="qb-row end"><button class="btn sm primary" data-test="query-apply" ?disabled=${!value} @click=${() => this.apply(value)}>${this.open?.kind === "editor" && this.open.index !== null ? "Change" : "Add"}</button></div>`}
    </div>`;
  }

  // --- render

  private fieldList() {
    // a field stays if its name holds what is typed, anywhere in it
    const find = this.find.trim().toLowerCase();
    // (by their groups, in the order of the groups; within a group as they are offered)
    const rank = (f: QueryField) => { const i = GROUPS.indexOf(f.group); return i < 0 ? GROUPS.length : i; };
    const found = this.fields.filter((f) => f.name.toLowerCase().includes(find)).sort((a, b) => rank(a) - rank(b));
    // the list is a menu of @corestone/ui: the arrow keys move through it
    const key = found.map((f) => f.id).join("\n");
    if (this.fieldMenu?.key !== key) {
      const items = buildMenu(found.map((f) => ({ label: f.name, run: () => this.edit(f, null) })));
      items.forEach((b, i) => { b.dataset.field = found[i].id; b.dataset.group = found[i].group; });
      this.fieldMenu = { key, items };
    }
    const items = this.fieldMenu.items;
    // a group is closed and opened by its heading, like a folder; what is closed is kept for the
    // session, the same for every list of fields (of each kind, in the picker, at an end). While
    // a name is typed every group shows what was found.
    const closed = new Set(find ? [] : prefs.json<string[]>(GROUPS_CLOSED, [], { session: true }));
    const toggle = (g: string) => {
      const next = new Set(prefs.json<string[]>(GROUPS_CLOSED, [], { session: true }));
      if (!next.delete(g)) next.add(g);
      prefs.setJson(GROUPS_CLOSED, [...next], { session: true });
      this.requestUpdate();
    };
    const open = items.filter((b) => !closed.has(b.dataset.group!));
    return html`
     <div class="menu-like qb-col" data-test="query-fields" role="menu" aria-label="Fields">
      <input type="search" class="qb-find" data-test="query-find" placeholder="Find a field…" aria-label="Find a field" .value=${this.find}
        @input=${(e: Event) => { this.find = (e.target as HTMLInputElement).value; }}
        @keydown=${(e: KeyboardEvent) => {
          if (e.key === "Enter" && open.length) { e.preventDefault(); open[0].click(); }
          if (e.key === "ArrowDown") { e.preventDefault(); open[0]?.focus(); }
        }} />
      ${found.length ? nothing : html`<div class="muted small qb-none">No field with this name.</div>`}
      ${[...new Set(found.map((f) => f.group))].map((g) => html`<div class="group qb-group" role="button" tabindex="0" data-test="query-group" aria-expanded=${closed.has(g) ? "false" : "true"}
        title=${closed.has(g) ? "Show these fields" : "Hide these fields"} @click=${() => toggle(g)}
        @keydown=${(e: KeyboardEvent) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); toggle(g); } }}>${g}</div>${closed.has(g) ? nothing : items.filter((b) => b.dataset.group === g)}`)}
     </div>
     ${this.history.length ? html`<div class="menu-like qb-col qb-history" data-test="query-history">
      <div class="group">History</div>
      ${[...this.history.filter((h) => h.pinned), ...this.history.filter((h) => !h.pinned)].map((h) => html`<div class="qb-kept">
        <button class="item" data-test="query-history-item" title="Add this criterion again" @click=${() => { this.remember(h.clause); this.place({ ...h.clause, join: "AND" }, null); }}>${h.clause.not ? "NOT " : ""}${clauseLabel(h.clause)}</button>
        <button class="qb-pin ${h.pinned ? "on" : ""}" data-test="query-pin" aria-pressed=${h.pinned ? "true" : "false"}
          title=${h.pinned ? "Pinned: it is kept. Click to let it go with the others." : "Pin: keep it, however many follow"} aria-label="Pin"
          @click=${() => this.keep(this.history.map((x) => (x === h ? { ...x, pinned: !x.pinned } : x)))}>${markIcon("pin", 13)}</button>
      </div>`)}
     </div>` : nothing}`;
  }

  /** The text typed beside the criteria (or alone): words or a query, joined to the criteria by AND. */
  private input(besideCriteria: boolean) {
    return html`<input type="search" class=${besideCriteria ? "qb-typed" : ""} .value=${this.text} data-test="search" aria-label="Search or query"
      placeholder=${besideCriteria ? "and words or a query…" : this.placeholder} aria-invalid=${this.error ? "true" : "false"}
      title="Words find title, ID and text. A query names fields: type:task AND priority:high, status:(open review), NOT finished:true, folder:specs/*"
      @input=${(e: Event) => { this.text = (e.target as HTMLInputElement).value; window.clearTimeout(this.timer); this.timer = window.setTimeout(() => void this.run(true), 250); }}
      @keydown=${(e: KeyboardEvent) => { if (e.key === "Enter") void this.run(false); }} />`;
  }

  override render() {
    const built = this.clauses.length > 0;
    return html`
      <div class="qf-box ${this.error ? "invalid" : ""}">
        ${this.locked.map((l) => html`<span class="qb-clause qb-locked" data-test="query-locked" title=${l.title}>${markIcon("lock", 12)}<span class="qb-label">${l.label}</span></span>`)}
        <button class="qf-btn" data-test="query-add" title="Add a criterion" aria-label="Add a criterion"
          @click=${(e: Event) => {
            // a second click closes the list: the press already closed it, so it is not opened again
            if (this.open?.kind === "fields") { this.open = null; return; } // a second click closes the list
            this.find = "";
            this.show({ kind: "fields" }, e.currentTarget as HTMLElement);
            void this.updateComplete.then(() => this.querySelector<HTMLInputElement>("[data-test=query-find]")?.focus());
          }}>＋</button>
        ${built ? html`<div class="qb-clauses" data-test="query-clauses">${this.clauses.map((c, i) => html`
            ${i ? html`<button class="qb-join ${c.join.toLowerCase()}" data-test="query-join" title="How the two criteria are joined"
              @click=${(e: Event) => this.show({ kind: "join", index: i }, e.currentTarget as HTMLElement)}>${c.join}</button>` : nothing}
            <span class="qb-clause">
              ${c.not ? html`<button class="qb-not on" data-test="query-not" aria-pressed="true" title="Not: the criterion finds what does not match. A click switches it off; it is switched on where the criterion is changed."
                @click=${() => this.built(this.clauses.map((x, j) => (j === i ? { ...x, not: false } : x)))}>NOT</button>` : nothing}
              <button class="qb-label" data-test="query-clause" title="Change" @click=${(e: Event) => this.edit(this.fieldOf(c), i, (e.currentTarget as HTMLElement).parentElement)}>${clauseLabel(c)}</button>
              <button class="qb-remove" data-test="query-remove" aria-label="Remove the criterion" title="Remove" @click=${() => this.built(this.clauses.filter((_, j) => j !== i))}>×</button>
            </span>`)}${this.input(true)}</div>
          <button class="qf-btn" data-test="query-as-text" title="Edit all as text. A text cannot be turned back into criteria." @click=${this.asText}>Aa</button>
          <button class="qf-btn" data-test="query-clear" title="Clear" aria-label="Clear the query" @click=${() => { this.text = ""; this.built([]); }}>×</button>`
        : this.input(false)}
      </div>
      ${!this.open && (this.error || this.warnings.length) ? html`<div class="query-notes">
        ${this.error ? html`<div class="query-note error" role="alert" data-test="query-error">${this.error}</div>` : nothing}
        ${this.warnings.map((w) => html`<div class="query-note" data-test="query-warning">${w.message}</div>`)}
      </div>` : nothing}`;
  }
}
