import { defineConfig, devices } from "@playwright/test";

import { webUrl } from "./tests/support/environment";

// Starts nothing: the web application, the API and its services must already be running.
export default defineConfig({
  testDir: "tests",
  forbidOnly: Boolean(process.env.CI),
  workers: 2,
  reporter: "list",
  use: { baseURL: webUrl, trace: "retain-on-failure" },
  projects: [{ name: "chromium", use: { ...devices["Desktop Chrome"] } }],
});
