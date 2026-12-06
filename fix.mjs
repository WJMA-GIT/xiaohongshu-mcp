import fs from "node:fs";
const w = process.argv[2];
const EOL = "\r\n";
const read = (f) => fs.readFileSync(`${w}/${f}`, "utf8");
const write = (f, t) => fs.writeFileSync(`${w}/${f}`, t);
const re = /<<<<<<< HEAD\r?\n([\s\S]*?)=======\r?\n([\s\S]*?)>>>>>>> pr433\r?\n/;
const reHead = /<<<<<<< HEAD\r?\n([\s\S]*?)=======\r?\n[\s\S]*?>>>>>>> pr433\r?\n/;

let r = read("routes.go");
r = r.replace(re, (_m, head, theirs) => head + theirs);
write("routes.go", r);

let m = read("mcp_server.go");
m = m.replace(reHead, (_m, head) => head);
m = m.replace(/Registered %d MCP tools", 20\)/, 'Registered %d MCP tools", 21)');
write("mcp_server.go", m);

for (const f of ["routes.go", "mcp_server.go"]) {
  const t = read(f);
  console.log(f, "markers:", (t.match(/^(<<<<<<<|=======|>>>>>>>)/gm) || []).length, "| tools line:", (t.match(/Registered %d MCP tools", \d+/) || [""])[0]);
}