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

// An array whose items match one of several schemas names the values and type of every one of them.
test("an array of anyOf items names the values and type of each branch", () => {
  const file = "docs/testdata/choice.schema.json"

  const lines = section(file, "Choice")

  assert.ok(lines.some((l) => l.includes("| Type | array of `all` or integer |")), lines.join("\n"))
})

// The rules of anyOf items list the values of each branch and the rules of every other branch as alternatives.
test("the rules of anyOf items show every branch as an alternative", () => {
  const file = "docs/testdata/choice.schema.json"

  const page = section(file, "Choice").join("\n")

  assert.match(page, /\| Values \| each `all`, or a value as described below \|/)
  assert.match(page, /\| Or range \| each 1 to 9 \|/)
  assert.match(page, /\| Values \| each `first` or `last`, or a value as described below \|/)
  assert.match(page, /Or each matches:\n\n```text\n\^mark-\n```/)
})

// A type written as a list names every type it holds.
test("a type written as a list joins its types", () => {
  const file = "docs/testdata/choice.schema.json"

  const lines = section(file, "Choice")

  assert.ok(lines.some((l) => l.includes("| Type | integer or null |")), lines.join("\n"))
})

// A property that sets a keyword its referenced schema sets differently stops the generator.
test("a property that contradicts its referenced schema stops the generator", () => {
  const file = "docs/testdata/conflict.schema.json"

  const run = () => section(file, "Conflict")

  assert.throws(run, /type/)
})

// Two different definitions that would share one anchor stop the generator.
test("two definitions with the same anchor stop the generator", () => {
  const file = "docs/testdata/twins.schema.json"

  const run = () => section(file, "Twins")

  assert.throws(run, /#item/)
})

// A link to a definition no schema holds stops the generator.
test("a link to a missing definition stops the generator", () => {
  const file = "docs/testdata/missing.schema.json"

  const run = () => section(file, "Missing")

  assert.throws(run, /defines no #\/\$defs\/absent/)
})
