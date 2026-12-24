import Ajv from "ajv"
import standalone from "ajv/dist/standalone/index.js"
import { readFileSync } from "node:fs"
import { buildSync } from "esbuild"
const ajv = new Ajv({ strict: false, code: { source: true, esm: true } })
for (const name of ["project", "node", "manifest"])
  ajv.addSchema(
    JSON.parse(readFileSync("../schemas/" + name + ".v1.json")),
    name,
  )
buildSync({
  stdin: {
    contents: standalone.default(ajv, {
      project: "project",
      node: "node",
      manifest: "manifest",
    }),
    resolveDir: process.cwd(),
  },
  bundle: true,
  format: "esm",
  outfile: "src/validators.js",
})
