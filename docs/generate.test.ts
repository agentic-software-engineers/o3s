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

// An array whose items match one of several schemas names the type of every one of them.
test("an array of anyOf items names the type of each branch", () => {
  const file = "docs/testdata/choice.schema.json"

  const lines = section(file, "Choice")

  assert.ok(lines.some((l) => l.includes("| Type | array of string or integer |")), lines.join("\n"))
})
