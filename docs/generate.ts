// Writes docs/content/configuration.mdx from the schemas of a home's settings and of a feature's o3s metadata, one
// table row per property at every depth. The docs site runs it before copying docs/content.
import { readFileSync, writeFileSync } from "node:fs"
import { dirname, join } from "node:path"

type Schema = {
  $ref?: string
  anyOf?: Schema[]
  default?: unknown
  dependentRequired?: Record<string, string[]>
  description?: string
  enum?: unknown[]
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
  type?: string
  uniqueItems?: boolean
  $defs?: Record<string, Schema>
}

const home = "internal/home/stack/o3s.schema.json"
const feature = "internal/registry/feature.schema.json"
const example = "internal/config/testdata/example/o3s.json"
const out = "docs/content/configuration.mdx"

// text in a table cell: MDX reads braces and angle brackets, tables split on pipes
const text = (s = "") => s.replace(/[{}|]/g, "\\$&").replace(/</g, "&lt;")
const code = (s: unknown) => `\`${String(s).replace(/\|/g, "\\|")}\``
const table = (head: string[], rows: string[][]) =>
  [`| ${head.join(" | ")} |`, `|${head.map(() => "---").join("|")}|`, ...rows.map((r) => `| ${r.join(" | ")} |`)].join("\n")
const list = (items: string[], last: string) =>
  items.length > 1 ? `${items.slice(0, -1).join(", ")} ${last} ${items.at(-1)}` : (items[0] ?? "")

const read = (file: string): Schema => JSON.parse(readFileSync(file, "utf8"))

// resolve finds the schema a reference points to, in the same file or in one next to it
function resolve(ref: string, file: string): { node: Schema; file: string } {
  const [path, pointer = ""] = ref.split("#")
  const target = path ? join(dirname(file), path) : file
  const node = pointer
    .split("/")
    .filter(Boolean)
    .reduce((n: any, key) => n[key], read(target))
  return { node, file: target }
}

// merge folds a referenced schema into the node that refers to it, the node's own keywords taking precedence
function merge(node: Schema, file: string): Schema {
  // Keep a node that refers to nothing as it stands
  if (!node.$ref) return node
  const { node: base, file: baseFile } = resolve(node.$ref, file)
  const resolved = merge(base, baseFile)
  return {
    ...resolved,
    ...node,
    properties: { ...resolved.properties, ...node.properties },
    required: [...(resolved.required ?? []), ...(node.required ?? [])],
  }
}

// named gives the definition an array's items stand for as a whole, which gets a table of its own
const named = (node?: Schema) =>
  node?.$ref?.startsWith("#/$defs/") && Object.keys(node).length === 1 ? node.$ref.slice("#/$defs/".length) : undefined

// type names the JSON type of a value
function type(node: Schema): string {
  // Describe an array by what it holds
  if (node.type === "array") {
    const def = named(node.items)
    return def ? `array of [${def}](#${def})` : `array of ${type(node.items ?? {})}`
  }
  return node.type ?? (node.enum ? typeof node.enum[0] : "")
}

// limits names what a value may be, prefixed for the values an array holds
function limits(node: Schema, each = ""): string[] {
  const s = (n: number) => (n > 1 ? "s" : "")
  const patterns = node.anyOf?.every((n) => n.pattern) ? node.anyOf.map((n) => code(n.pattern)) : []
  const rules: [unknown, () => string][] = [
    [node.enum, () => `${each}${node.enum!.length > 1 ? "one of" : "only"} ${list(node.enum!.map(code), "or")}`],
    [node.default !== undefined, () => `default ${code(JSON.stringify(node.default))}`],
    [node.minimum !== undefined && node.maximum !== undefined, () => `${each}from ${node.minimum} to ${node.maximum}`],
    [node.minLength, () => `${each}at least ${node.minLength} character${s(node.minLength!)}`],
    [node.minItems, () => `at least ${node.minItems} item${s(node.minItems!)}`],
    [node.minProperties, () => `at least ${node.minProperties} propert${node.minProperties! > 1 ? "ies" : "y"}`],
    [node.uniqueItems, () => "unique items"],
    [node.pattern, () => `${each}matches ${code(node.pattern)}`],
    [patterns.length, () => `${each}matches ${list(patterns, "or")}`],
    [node.not?.pattern, () => `${each}never matches ${code(node.not!.pattern)}`],
  ]
  const own = rules.filter(([set]) => set).map(([, rule]) => rule())
  const items = node.type === "array" && node.items && !named(node.items) ? limits(node.items, "each ") : []
  return [...own, ...items]
}

// rows lists every property of an object and of the objects inside it, each under its path
function rows(object: Schema, file: string, path = ""): string[][] {
  const node = merge(object, file)
  const required = new Set(node.required ?? [])
  const apart = node.not?.required ?? []
  const result: string[][] = []
  // Describe every property, then the ones nested in it
  for (const [name, raw] of Object.entries(node.properties ?? {}).sort(([a], [b]) => (a < b ? -1 : 1))) {
    const prop = merge(raw, file)
    const at = path ? `${path}.${name}` : name
    const rules = [
      ...(required.has(name) ? ["required"] : []),
      ...limits(prop),
      ...(node.dependentRequired?.[name] ? [`needs ${list(node.dependentRequired[name].map(code), "and")}`] : []),
      ...(apart.includes(name) ? [`never with ${list(apart.filter((n) => n !== name).map(code), "or")}`] : []),
    ]
    result.push([code(at), type(prop), rules.join(", "), text(prop.description)])
    // Open the object the property holds
    if (prop.type === "object") result.push(...rows(prop, file, at))
    // Open the objects an array holds, unless they make a definition of their own
    if (prop.type === "array" && prop.items?.type === "object" && !named(prop.items)) result.push(...rows(prop.items, file, `${at}[]`))
  }
  return result
}

// section writes one schema's description, any lines that lead into its table, the table, and a table for every
// definition its arrays name
function section(file: string, lead: string[] = []): string[] {
  const schema = read(file)
  const head = ["Property", "Type", "Rules", "Description"]
  const defs = new Set(
    Object.values(schema.properties ?? {})
      .map((p) => named(p.items))
      .filter((d) => d !== undefined),
  )
  const lines = [text(schema.description), "", ...lead, table(head, rows(schema, file))]
  // Give every named definition its own heading to link to
  for (const def of [...defs].sort()) {
    const node = schema.$defs?.[def] ?? {}
    lines.push("", `### ${def}`, "", text(node.description), "", table(head, rows(node, file)))
  }
  return lines
}

const page = [
  "---",
  "title: Configuration",
  "description: The settings of a home and the metadata a feature brings to it.",
  "---",
  "",
  "Two files tell o3s what a cage may do. A home keeps its settings in `o3s.json`, and a dev container feature names what it needs at `customizations.o3s` of its `devcontainer-feature.json`. Each table here comes from the JSON schema o3s ships for that file.",
  "",
  "## Home settings",
  "",
  ...section(home, ["```json title=\"o3s.json\"", readFileSync(example, "utf8").trimEnd(), "```", ""]),
  "",
  "## Feature metadata",
  "",
  ...section(feature),
]

writeFileSync(out, `${page.join("\n").trimEnd()}\n`)
