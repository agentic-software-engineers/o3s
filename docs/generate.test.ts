import assert from "node:assert/strict"
import { existsSync, globSync, readFileSync } from "node:fs"
import { basename, dirname, join } from "node:path"
import { test } from "node:test"
import { commandsOut, dangling, merge, out, section } from "./generate.ts"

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

// An anyOf branch with fixed values and further rules shows those rules beside its values.
test("an anyOf branch with values and rules shows both", () => {
  const file = "docs/testdata/choice.schema.json"

  const page = section(file, "Choice").join("\n")

  assert.match(page, /\| Values \| each `none`, or a value as described below \|/)
  assert.match(page, /\| Or values \| each one of `red` or `blue` \|/)
  assert.match(page, /\| And length \| each at least 4 characters \|/)
})

// A property and its referenced schema that require the same field require it once.
test("a field both schemas require is required once", () => {
  const file = "docs/testdata/required.schema.json"

  const node = merge({ $ref: "#/$defs/entry", required: ["count"] }, file)

  assert.deepEqual(node.required, ["count"])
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

// The docs open on the introduction, then the Guide folder, a folder group that leaves every page's URL as it was.
test("the docs list the introduction, then the Guide folder", () => {
  const meta = JSON.parse(readFileSync("docs/content/meta.json", "utf8"))

  assert.deepEqual(meta.pages, ["index", "(guide)"])
})

// The generator writes its pages into the Guide folder, which lists them beside the pages it keeps.
test("the generated pages sit in the Guide folder that lists them", () => {
  const generated = [out, commandsOut]

  // Require every generated page in the Guide folder's list
  for (const page of generated) {
    const meta = JSON.parse(readFileSync(join(dirname(page), "meta.json"), "utf8"))
    assert.equal(meta.title, "Guide", page)
    assert.ok(meta.pages.includes(basename(page, ".mdx")), `${page} is missing from ${JSON.stringify(meta.pages)}`)
  }
  const folder = dirname(out)
  const meta = JSON.parse(readFileSync(join(folder, "meta.json"), "utf8"))
  // Require every page the folder lists and keeps itself to stand in it
  for (const page of meta.pages) {
    const file = join(folder, `${page}.mdx`)
    // Leave out the pages the generator writes
    if (generated.includes(file)) {
      continue
    }
    assert.ok(existsSync(file), `${file} is missing`)
  }
})

// Every CI job the support page names is a job of the workflow it names, so the page changes with the checks.
test("the support page names only jobs its workflows hold", () => {
  const page = readFileSync("docs/content/(guide)/support.mdx", "utf8")
  const named = [...page.matchAll(/`(?<file>[\w-]+\.yaml): (?<job>[\w-]+)`/g)].map((m) => m.groups!)

  assert.ok(named.length > 0, "the support page names no job")
  // Require every job in the workflow's list of jobs
  for (const { file, job } of named) {
    const workflow = readFileSync(join(".github/workflows", file), "utf8")
    const jobs = workflow.slice(workflow.indexOf("\njobs:\n"))
    assert.match(jobs, new RegExp(`\\n  ${job}:\\n`), `${file} holds no job ${job}`)
  }
})

// Every row of the support page names the jobs that check its system, and every runner it names is one its jobs'
// workflows run on, so a runner CI drops leaves the page failing until it drops the runner too.
test("the support page names for each system the runners its jobs run on", () => {
  const page = readFileSync("docs/content/(guide)/support.mdx", "utf8")
  const rows = page.split("\n").filter((line) => line.startsWith("| ") && !line.startsWith("| System "))
  const runners = rows.flatMap((row) => [...row.matchAll(/`(?<runner>(?:ubuntu|macos|windows)-[\w.-]+)`/g)])

  assert.ok(runners.length > 0, "the support page names no runner")
  // Require every row's jobs, and each of its runners in a workflow of those jobs
  for (const row of rows) {
    const files = [...row.matchAll(/`(?<file>[\w-]+\.yaml): [\w-]+`/g)].map((m) => m.groups!.file)
    assert.ok(files.length > 0, `the support row names no job: ${row}`)
    // Require each runner as a whole label in one of the row's workflows
    for (const m of row.matchAll(/`(?<runner>(?:ubuntu|macos|windows)-[\w.-]+)`/g)) {
      const runner = m.groups!.runner
      const label = new RegExp(`(?<![\\w.-])${runner.replaceAll(".", "\\.")}(?![\\w.-])`)
      assert.ok(
        files.some((file) => label.test(readFileSync(join(".github/workflows", file), "utf8"))),
        `no workflow of the row runs on ${runner}: ${row}`,
      )
    }
  }
})

// Every test the threat model names is a Go test of the package it names, so the page changes with the tests.
test("the threat model names only tests its packages hold", () => {
  const page = readFileSync("docs/content/(guide)/threat-model.mdx", "utf8")
  const named = [...page.matchAll(/`(?<pkg>[\w/]+): (?<name>Test\w+)`/g)].map((m) => m.groups!)

  assert.ok(named.length > 0, "the threat model names no test")
  // Require every test among the test files of its package
  for (const { pkg, name } of named) {
    const held = globSync(join(pkg, "*_test.go")).some((file) => readFileSync(file, "utf8").includes(`\nfunc ${name}(`))
    assert.ok(held, `${pkg} holds no test ${name}`)
  }
})
