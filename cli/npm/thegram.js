#!/usr/bin/env node
"use strict";

const { spawnSync } = require("node:child_process");
const { join } = require("node:path");

const arch = process.arch === "x64" ? "amd64" : process.arch;
const [system, name] = process.platform === "win32" ? ["windows", "thegram.exe"] : [process.platform, "thegram"];
const program = join(__dirname, `${system}-${arch}`, name);
const { error, signal, status } = spawnSync(program, process.argv.slice(2), { stdio: "inherit" });

if (error) {
  console.error(`thegram: ${error.message}`);
  process.exitCode = 1;
} else if (signal) {
  process.kill(process.pid, signal);
} else {
  process.exitCode = status;
}
