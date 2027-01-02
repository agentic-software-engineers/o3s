import assert from "node:assert/strict"
import { execFileSync } from "node:child_process"
import { existsSync, mkdtempSync, readFileSync, writeFileSync } from "node:fs"
import { tmpdir } from "node:os"
import { basename, dirname, join } from "node:path"
import { test } from "node:test"
import { commandsOut, dangling, dated, lastmod, merge, out, section } from "./generate.ts"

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

// A page takes the date of the newest commit among the files it is made of, each file by its own last commit.
test("a page takes the date of the newest commit of its files", () => {
  const dir = mkdtempSync(join(tmpdir(), "lastmod-"))
  const git = (date: string, ...args: string[]) =>
    execFileSync("git", ["-c", "user.name=example", "-c", "user.email=user@example.com", ...args], {
      cwd: dir,
      env: { ...process.env, GIT_AUTHOR_DATE: date, GIT_COMMITTER_DATE: date },
    })
  git("2006-01-02T15:04:05+00:00", "init", "--quiet")
  // Commit each file on a day of its own
  for (const [file, date] of [["a.json", "2006-01-02T15:04:05+00:00"], ["b.json", "2006-01-03T15:04:05+02:00"]]) {
    writeFileSync(join(dir, file), "{}\n")
    git(date, "add", file)
    git(date, "commit", "--quiet", "-m", file)
  }

  assert.equal(lastmod(["a.json"], dir), "2006-01-02T15:04:05Z")
  assert.equal(lastmod(["a.json", "b.json"], dir), "2006-01-03T15:04:05+02:00")
  assert.throws(() => lastmod(["c.json"], dir), /no commit holds c.json/)
})

// The date lands in the page's frontmatter as lastmod, after the keys the page names itself.
test("the date lands last in the page's frontmatter", () => {
  const page = ["---", "title: Commands", "---", "", "Text."]

  const want = ["---", "title: Commands", "lastmod: 2006-01-02T15:04:05Z", "---", "", "Text."]
  assert.deepEqual(dated(page, "2006-01-02T15:04:05Z"), want)
})
