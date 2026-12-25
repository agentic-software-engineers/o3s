import assert from "node:assert/strict"
import { test } from "node:test"
import { dangling, section } from "./generate.ts"

// A definition linked from a schema beside the page's own gets a section with its description.
test("a definition linked from a sibling schema gets its own section", () => {
  const file = "docs/testdata/outer.schema.json"

  const lines = section(file, "Outer")

  assert.deepEqual(dangling(lines), [])
  assert.ok(lines.includes("One part of a group."), lines.join("\n"))
})

// Two different definitions of the same name leave their links without one section to land on.
test("two definitions of the same name fail the page check", () => {
  const file = "docs/testdata/twins.schema.json"

  const lines = section(file, "Twins")

  assert.deepEqual(dangling(lines), ["item-definition", "item-definition"])
})

// A field and a definition of the same name each keep an id of their own, and links reach the definition.
test("a field and a definition of the same name keep apart", () => {
  const file = "docs/testdata/namesake.schema.json"

  const lines = section(file, "Namesake")

  assert.ok(lines.includes("## Entry [#entry-definition]"), lines.join("\n"))
  assert.ok(lines.some((l) => l.includes("[entry](#entry-definition)")), lines.join("\n"))
  assert.deepEqual(dangling(lines), [])
})

// A link to an id that two headings want fails the page check.
test("a link to an id two headings want fails the page check", () => {
  const page = ["## Entry", "", "### `entry`", "", "See [entry](#entry)."]

  const missing = dangling(page)

  assert.deepEqual(missing, ["entry"])
})

// A link to a definition no schema holds stops the generator.
test("a link to a missing definition stops the generator", () => {
  const file = "docs/testdata/missing.schema.json"

  const run = () => section(file, "Missing")

  assert.throws(run, /defines no #\/\$defs\/absent/)
})
