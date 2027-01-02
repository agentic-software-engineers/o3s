// Writes docs/content/(guide)/configuration.mdx from the schemas of a home's settings and of a feature's o3s metadata,
// one section per property at every depth with its rules in a small table, and docs/content/(guide)/commands.mdx from
// the command tree in docs/commands.json, one section per command with its usage and flags. Each page names in its
// frontmatter as lastmod, the key Hugo's front matter and the sitemap's <lastmod> use, when the newest commit of the
// files it is made of landed. The docs site runs it before copying docs/content, from a clone with that history.
import { execFileSync } from "node:child_process"
import { readFileSync, writeFileSync } from "node:fs"
import { dirname, join, relative } from "node:path"

type Schema = {
  $ref?: string
  anyOf?: Schema[]
  const?: unknown
  default?: unknown
  dependentRequired?: Record<string, string[]>
  description?: string
  enum?: unknown[]
  examples?: unknown[]
  "x-refused-examples"?: unknown[]
  items?: Schema
  maximum?: number
  minItems?: number
  minLength?: number
  minProperties?: number
  minimum?: number
  not?: Schema
  pattern?: string
  properties?: Record<string, Schema>
  required?: string[]
  title?: string
  type?: string | string[]
  uniqueItems?: boolean
  $defs?: Record<string, Schema>
}

const home = "schema/o3s.schema.json"
const feature = "schema/feature.schema.json"
const example = "internal/config/testdata/example/o3s.json"
export const out = "docs/content/(guide)/configuration.mdx"
const commands = "docs/commands.json"
export const commandsOut = "docs/content/(guide)/commands.mdx"

// text in a table cell: MDX reads braces and angle brackets, tables split on pipes
const text = (s = "") => s.replace(/[{}|]/g, "\\$&").replace(/</g, "&lt;")
const code = (s: unknown) => `\`${String(s).replace(/\|/g, "\\|")}\``
const table = (head: string[], rows: string[][]) =>
  [`| ${head.join(" | ")} |`, `|${head.map(() => "---").join("|")}|`, ...rows.map((r) => `| ${r.join(" | ")} |`)].join("\n")
const list = (items: string[], last: string) =>
  items.length > 1 ? `${items.slice(0, -1).join(", ")} ${last} ${items.at(-1)}` : (items[0] ?? "")

// sources are the files the generator read, so each page names when the files it is made of last changed
const sources = new Set<string>()
// source reads a file the pages are made of and notes it among the sources
const source = (file: string) => {
  sources.add(file)
  return readFileSync(file, "utf8")
}

const read = (file: string): Schema => JSON.parse(source(file))

// lastmod is when the newest commit of the files landed, in ISO 8601 with its offset, as git names a commit's time
export function lastmod(files: string[], cwd = "."): string {
  const date = execFileSync("git", ["log", "-1", "--format=%cI", "--", ...files], { cwd, encoding: "utf8" }).trim()
  // Stop where no commit holds the files, so a page never takes another date in place of its own
  if (!date) throw new Error(`no commit holds ${files.join(", ")}`)
  return date
}

// dated names a page's date in its frontmatter, last among its keys
export const dated = (page: string[], date: string) => {
  const end = page.indexOf("---", 1)
  return [...page.slice(0, end), `lastmod: ${date}`, ...page.slice(end)]
}

// made makes a page and dates it by the files it read, the generator itself among them
function made(make: () => string[]): string[] {
  sources.clear()
  const page = make()
  return dated(page, lastmod([...sources, "docs/generate.ts"]))
}

// anchor gives the id the docs site makes of a heading's text, the way GitHub slugs one: lowercase, with punctuation
// dropped and every space a hyphen
const anchor = (heading: string) =>
  heading
    .toLowerCase()
    .replace(/[^\p{L}\p{M}\p{N}\p{Pc} -]/gu, "")
    .replace(/ /g, "-")

// explicit matches the id a heading names for itself at its end, written [#id], the way the docs site reads it
const explicit = /\s*\[#(?<id>[^]+?)]\s*$/

// dangling lists the anchors a page links to that no heading holds alone: none of its headings receives the id, or
// more than one heading wants it. A heading wants the id it names for itself or the one its text makes, and a repeat
// receives the first free number after the id it wants, the way the docs site numbers it.
export function dangling(page: string[]): string[] {
  const ids = new Set<string>()
  const wants = new Map<string, number>()
  const links: string[] = []
  let fenced = false
  // Read the headings and links of the prose, leaving code blocks aside
  for (const line of page.join("\n").split("\n")) {
    // Enter or leave a code block at its fence
    if (line.startsWith("```")) {
      fenced = !fenced
      continue
    }
    // Pass over what a code block holds
    if (fenced) continue
    const heading = /^#{1,6} (.+)$/.exec(line)
    // Record the id a heading wants and the one it receives
    if (heading) {
      const named = explicit.exec(heading[1])?.groups?.id
      const id = named ?? anchor(heading[1].replace(/`/g, ""))
      wants.set(id, (wants.get(id) ?? 0) + 1)
      let unique = id
      // Count up until the id is free, for a heading whose text makes its id
      for (let n = 1; !named && ids.has(unique); n++) unique = `${id}-${n}`
      ids.add(unique)
    }
    links.push(...[...line.matchAll(/\]\(#([^)]*)\)/g)].map((m) => m[1]))
  }
  return links.filter((link) => !ids.has(link) || (wants.get(link) ?? 0) > 1)
}

// write saves a page once every link in it leads to one of its headings
function write(file: string, page: string[]) {
  const missing = [...new Set(dangling(page))]
  // Stop with the anchors that lead nowhere or to more than one heading
  if (missing.length) {
    throw new Error(`${file} links to anchors no heading holds alone: ${missing.map((a) => `#${a}`).join(", ")}`)
  }
  writeFileSync(file, `${page.join("\n").trimEnd()}\n`)
}

// resolve finds the schema a reference points to, in the same file or in one next to it
function resolve(ref: string, file: string): { node: Schema; file: string } {
  const [path, pointer = ""] = ref.split("#")
  const target = path ? join(dirname(file), path) : file
  const node = pointer
    .split("/")
    .filter(Boolean)
    .reduce((n: any, key) => {
      // Stop at a step of the pointer the schema lacks
      if (n?.[key] === undefined) throw new Error(`${target} defines no #${pointer}, which ${file} refers to`)
      return n[key]
    }, read(target))
  return { node, file: target }
}

// rebase rewrites the references of a schema read from one file so they point to the same targets from another
function rebase(node: any, from: string, to: string): any {
  // Keep a schema read from the same file as it stands
  if (from === to) return node
  // Rewrite every entry of a list
  if (Array.isArray(node)) return node.map((n) => rebase(n, from, to))
  // Keep a plain value as it is
  if (typeof node !== "object" || node === null) return node
  return Object.fromEntries(
    Object.entries(node).map(([key, value]) => {
      // Point a reference at its target as seen from the other file
      if (key === "$ref" && typeof value === "string") {
        const [path, pointer = ""] = value.split("#")
        const target = path ? join(dirname(from), path) : from
        return [key, `${target === to ? "" : relative(dirname(to), target)}#${pointer}`]
      }
      return [key, rebase(value, from, to)]
    }),
  )
}

// merge folds a referenced schema into the node that refers to it, so a value meets the rules of both the node and
// its reference
export function merge(node: Schema, file: string): Schema {
  // Keep a node that refers to nothing as it stands
  if (!node.$ref) return node
  const { node: base, file: baseFile } = resolve(node.$ref, file)
  const resolved = merge(rebase(base, baseFile, file), file)
  const { $ref, ...rest } = node
  return overlay(resolved, rest)
}

// annotations names the keywords that describe a value without ruling on it, which a referring schema may restate
const annotations = new Set(["$comment", "default", "description", "examples", "title", "x-refused-examples"])

// folded names the keywords overlay combines from both schemas instead of comparing them
const folded = new Set(["items", "properties", "required"])

// overlay folds one schema over another that applies to the same value, so the value meets both, combining their
// properties, items and required names and stopping where the two rule on a keyword differently
function overlay(base: Schema, top: Schema): Schema {
  const [below, above] = [base as Schema | boolean, top as Schema | boolean]
  // Let a schema that refuses every value refuse it in the fold too
  if (below === false || above === false) return false as unknown as Schema
  // Keep the rules of the other schema where one takes every value
  if (below === true || above === true) return (below === true ? top : base)
  // Stop on two references, whose targets the fold cannot compare
  if (base.$ref && top.$ref) throw new Error(`both schemas refer on, to ${base.$ref} and ${top.$ref}`)
  // Stop on a rule the two schemas set differently, which a fold would otherwise settle for one of them
  for (const [key, value] of Object.entries(top)) {
    const ruled = key in base && !folded.has(key) && !annotations.has(key)
    // Name the keyword and both values
    if (ruled && JSON.stringify((base as any)[key]) !== JSON.stringify(value)) {
      throw new Error(`both schemas set ${key}, to ${JSON.stringify((base as any)[key])} and ${JSON.stringify(value)}`)
    }
  }
  const properties = { ...base.properties }
  // Fold each property of the top schema over the one of the same name below it
  for (const [name, prop] of Object.entries(top.properties ?? {})) {
    properties[name] = name in properties ? overlay(properties[name], prop) : prop
  }
  // Keep to the keywords either schema has, so a bare reference stays one
  return {
    ...base,
    ...top,
    ...(base.properties || top.properties ? { properties } : {}),
    ...(base.required || top.required ? { required: [...new Set([...(base.required ?? []), ...(top.required ?? [])])] } : {}),
    ...(base.items && top.items ? { items: overlay(base.items, top.items) } : {}),
  }
}

// named gives the reference to the definition an array's items stand for as a whole, which gets a section of its own
const named = (node?: Schema) =>
  node?.$ref && /#\/\$defs\/[^/]+$/.test(node.$ref) && Object.keys(node).length === 1 ? node.$ref : undefined

// definition gives the name of the definition a reference points to
const definition = (ref: string) => ref.slice(ref.lastIndexOf("/") + 1)

// place gives the heading of the section a definition's reference leads to, its name capitalized, and the id it
// names for itself, which links to it take and no field heading makes
function place(ref: string): { heading: string; anchor: string } {
  const def = definition(ref)
  return { heading: `${def.charAt(0).toUpperCase()}${def.slice(1)}`, anchor: anchor(`${def} definition`) }
}

// fixed gives the values a schema allows one by one, through its enum or its const
const fixed = (node: Schema) => node.enum ?? (node.const !== undefined ? [node.const] : undefined)

// bare tells whether a schema allows its fixed values alone, with no rule beyond its type and annotations
const bare = (node: Schema) =>
  fixed(node) !== undefined && Object.keys(node).every((key) => ["const", "enum", "type"].includes(key) || annotations.has(key))

// type names the JSON type of a value, linking a named definition to its section and noting its reference in links
function type(node: Schema, file: string, links: Set<string>): string {
  // Describe an array by what it holds
  if (node.type === "array") {
    const ref = named(node.items)
    // Link the definition the items stand for, which then needs a section of its own
    if (ref) {
      links.add(ref)
      return `array of [${definition(ref)}](#${place(ref).anchor})`
    }
    return `array of ${type(merge(node.items ?? {}, file), file, links)}`
  }
  // Name a value that matches one of several schemas by the values or the type of each of them
  if (!node.type && node.anyOf) {
    const names = node.anyOf.map((n) => merge(n, file)).flatMap((n) => fixed(n)?.map(code) ?? [type(n, file, links)])
    return list([...new Set(names)], "or")
  }
  // Name a value of several types by every one of them
  if (Array.isArray(node.type)) return list(node.type, "or")
  const name = node.type ?? (node.enum ? typeof node.enum[0] : node.const !== undefined ? typeof node.const : "")
  // Stop on a value whose type the page leaves unnamed
  if (!name) throw new Error(`the schema value ${JSON.stringify(node)} names no type`)
  return name
}

type Rules = { rows: string[][]; patterns: [string, string, string[]][] }

// limits gathers what a value may be as table rows, and its patterns apart with the examples that match each, prefixed
// for the values an array holds
function limits(node: Schema, file: string, each = ""): Rules {
  const s = (n: number) => (n > 1 ? "s" : "")
  const rows: [unknown, string, () => string][] = [
    [node.enum, "Values", () => `${each}${node.enum!.length > 1 ? "one of" : "only"} ${list(node.enum!.map(code), "or")}`],
    [node.const !== undefined, "Values", () => `${each}only ${code(node.const)}`],
    [node.default !== undefined, "Default", () => code(JSON.stringify(node.default))],
    [node.minimum !== undefined && node.maximum !== undefined, "Range", () => `${each}${node.minimum} to ${node.maximum}`],
    [node.minLength, "Length", () => `${each}at least ${node.minLength} character${s(node.minLength!)}`],
    [node.minItems || node.uniqueItems, "Items", () => list([...(node.minItems ? [`at least ${node.minItems}`] : []), ...(node.uniqueItems ? ["unique"] : [])], "and")],
    [node.minProperties, "Properties", () => `at least ${node.minProperties}`],
  ]
  const label = (s: string) => s.charAt(0).toUpperCase() + s.slice(1)
  const branches = node.anyOf ? alternatives(node.anyOf, file, each) : { rows: [], patterns: [] }
  const patterns: [string, string, string[]][] = [
    ...(node.pattern ? [[label(`${each}matches`), node.pattern, (node.examples ?? []).map(String)] as [string, string, string[]]] : []),
    ...branches.patterns,
    ...(node.not?.pattern ? [[label(`${each}never matches`), node.not.pattern, (node["x-refused-examples"] ?? []).map(String)] as [string, string, string[]]] : []),
  ]
  const own = { rows: [...rows.filter(([set]) => set).map(([, name, value]) => [name, value()]), ...branches.rows], patterns }
  // Carry on to the values an array holds
  if (node.type === "array" && node.items && !named(node.items)) {
    const items = limits(merge(node.items, file), file, "each ")
    return { rows: [...own.rows, ...items.rows], patterns: [...own.patterns, ...items.patterns] }
  }
  return own
}

// alternatives gathers the rules of the schemas a value may match, one of them enough: the values of the schemas that
// allow fixed values alone on one row, then the rules of each other schema, its first rule led by "Or" once something
// comes before it and the rest by "And"
function alternatives(branches: Schema[], file: string, each: string): Rules {
  const merged = branches.map((n) => merge(n, file))
  const plain = merged.filter(bare)
  const values = plain.flatMap((n) => fixed(n)!)
  const others = merged.filter((n) => !bare(n))
  const out: Rules = { rows: [], patterns: [] }
  // List the fixed values first, pointing on to the other schemas where there are any
  if (values.length) {
    const words = others.length
      ? `${list(values.map(code), "or")}, or a value as described below`
      : `${values.length > 1 ? "one of" : "only"} ${list(values.map(code), "or")}`
    out.rows.push(["Values", `${each}${words}`])
  }
  // Add the rules of every other schema as one more alternative
  for (const branch of others) {
    const { rows, patterns } = limits(branch, file, each)
    const after = out.rows.length + out.patterns.length > 0
    const lead = (name: string, i: number) => {
      const word = i ? "And" : after ? "Or" : ""
      return word ? `${word} ${name.charAt(0).toLowerCase()}${name.slice(1)}` : name
    }
    out.rows.push(...rows.map(([name, value], i) => [lead(name, i), value]))
    out.patterns.push(...patterns.map(([name, p, ex], i): [string, string, string[]] => [lead(name, rows.length + i), p, ex]))
  }
  return out
}

// facts writes the table of what a value is and may be, with extra rows after its limits, followed by every pattern
// whole in a block of its own, named by what it asks of the value, after a block of the values it takes or, for a
// pattern the value stays apart from, the values it refuses
function facts(node: Schema, file: string, links: Set<string>, head: string[][] = [], tail: string[][] = []): string[] {
  const { rows, patterns } = limits(node, file)
  const lines = ["", table(["Name", "Value"], [["Type", type(node, file, links)], ...head, ...rows, ...tail])]
  // Show each pattern beside its examples
  for (const [label, pattern, examples] of patterns) {
    const kind = `${label.toLowerCase().endsWith("never matches") ? "Refused example" : "Example"}${examples.length > 1 ? "s" : ""}`
    lines.push("", `${kind}:`, "", "```text", ...examples, "```", "", `${label}:`, "", "```text", pattern, "```")
  }
  return lines
}

// fields writes a section for every property of an object and of the objects inside it, each under its path, and
// notes in links every definition the sections link to
function fields(object: Schema, file: string, links: Set<string>, path = ""): string[] {
  const node = merge(object, file)
  const required = new Set(node.required ?? [])
  const apart = node.not?.required ?? []
  const lines: string[] = []
  // Describe every property, then the ones nested in it
  for (const [name, raw] of Object.entries(node.properties ?? {}).sort(([a], [b]) => (a < b ? -1 : 1))) {
    // Pass over a property the schema rules out, which takes no value to describe
    if (typeof raw !== "object") continue
    const prop = merge(raw, file)
    const at = path ? `${path}.${name}` : name
    const needs = node.dependentRequired?.[name] ?? []
    const others = apart.includes(name) ? apart.filter((n) => n !== name) : []
    lines.push(
      "",
      `### ${code(at)}`,
      "",
      text(prop.description),
      ...facts(
        prop,
        file,
        links,
        required.has(name) ? [["Required", "yes"]] : [],
        [
          ...(needs.length ? [["Needs", list(needs.map(code), "and")]] : []),
          ...(others.length ? [["Never with", list(others.map(code), "or")]] : []),
        ],
      ),
    )
    // Open the object the property holds
    if (prop.type === "object") lines.push(...fields(prop, file, links, at))
    // Open the objects an array holds, unless they make a definition of their own
    if (prop.type === "array" && prop.items && !named(prop.items) && merge(prop.items, file).type === "object") {
      lines.push(...fields(prop.items, file, links, `${at}[]`))
    }
  }
  return lines
}

// section writes one schema under its heading with any lines that lead into its fields, followed by a section for
// every definition a link targets, at any depth, in the order of their names
export function section(file: string, heading: string, lead: string[] = []): string[] {
  const schema = read(file)
  const links = new Set<string>()
  const lines = [`## ${heading}`, "", text(schema.description), "", ...lead, ...fields(schema, file, links)]
  const defs = new Map<string, string[]>()
  // Write each linked definition once from the file its reference leads to, taking in the definitions its own
  // sections link to
  for (let ref = [...links][0]; ref !== undefined; ref = [...links].find((r) => !defs.has(r))) {
    const { node: found, file: at } = resolve(ref, file)
    const { heading: title, anchor: id } = place(ref)
    const raw = rebase(found, at, file)
    const node = merge(raw, file)
    const body = node.type === "object" ? fields(raw, file, links) : facts(node, file, links)
    defs.set(ref, ["", `## ${title} [#${id}]`, "", text(node.description), ...body])
  }
  // Give every linked definition its own heading to link to, in the order of their names
  const order = [...defs.keys()].sort((a, b) => (definition(a) < definition(b) ? -1 : 1))
  for (const ref of order) lines.push(...defs.get(ref)!)
  return lines
}

// configurationPage writes the Configuration page from both schemas
const configurationPage = () => [
  "---",
  "title: Configuration",
  "description: The rules of your cage, from hosts to secrets.",
  "---",
  "",
  "Two files tell o3s what a cage may do. A home keeps its settings in `o3s.json`, and a dev container feature names what it needs at `customizations.o3s` of its `devcontainer-feature.json`. Each section here comes from the JSON schema o3s ships for that file.",
  "",
  ...section(home, "Home settings", ["```json title=\"o3s.json\"", source(example).trimEnd(), "```"]),
  "",
  ...section(feature, "Feature metadata"),
]

type Flag = { name: string; shorthand?: string; type: string; default?: string; usage: string; global?: boolean }
type Command = { usage: string; short: string; flags?: Flag[] }

// flag writes one flag as a list item: its names, its type, what it does, and its default and reach where it has them
function flag(f: Flag): string {
  const names = [`--${f.name}`, ...(f.shorthand ? [`-${f.shorthand}`] : [])].map(code).join(", ")
  const facts = [
    ...(f.default ? [`Default ${code(f.default)}.`] : []),
    ...(f.global ? ["Every command takes it."] : []),
  ]
  return [`- ${names} (${f.type}): ${text(f.usage)}.`, ...facts].join(" ")
}

// commandsPage writes the Commands page from the command tree
const commandsPage = (tree: Record<string, Command> = JSON.parse(source(commands)).commands) => [
  "---",
  "title: Commands",
  "description: Every o3s command with its flags.",
  "---",
  "",
  "Each section here names one command, the line that runs it and the flags it takes. Run any of them with `--help` to see the same at your terminal.",
  // Give every command a section of its own, in the order of its path
  ...Object.entries(tree).flatMap(([path, c]) => [
    "",
    `## ${code(path)}`,
    "",
    `${text(c.short)}.`,
    "",
    "```text",
    c.usage,
    "```",
    ...(c.flags?.length ? ["", ...c.flags.map(flag)] : []),
  ]),
]

// Write both pages when run as the generator, leaving an import by its tests free of side effects
if (import.meta.main) {
  write(out, made(configurationPage))
  write(commandsOut, made(commandsPage))
}
