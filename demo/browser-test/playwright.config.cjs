const path = require("node:path");
const { defineConfig } = require("@playwright/test");

const siteDir = process.env.ORDER_INTAKE_SITE_DIR;
if (!siteDir) throw new Error("Set ORDER_INTAKE_SITE_DIR to the generated demo directory");

const baseURL = "http://127.0.0.1:8765";

module.exports = defineConfig({
  testDir: ".",
  use: {
    baseURL,
    channel: process.env.ORDER_INTAKE_CHROME_CHANNEL,
  },
  webServer: {
    command: "python3 -m http.server 8765 --bind 127.0.0.1",
    cwd: path.resolve(siteDir),
    url: baseURL,
  },
});
