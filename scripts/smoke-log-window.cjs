/* Stream enough short lines to evict the head with search off and on. */
async (page) => {
  page.setDefaultTimeout(7500);
  const errors = [];
  page.on("pageerror", (error) => errors.push(error.message));
  const metrics = {
    cpuPercent: 1,
    memoryBytes: 1,
    networkRxBytes: 0,
    networkTxBytes: 0,
    uptimeSeconds: 3,
  };
  const web = {
    ...metrics,
    id: "a".repeat(64),
    name: "web-1",
    service: "web",
    image: "fixture",
    state: "running",
    health: "healthy",
  };
  const project = {
    ...metrics,
    id: "compose:sample",
    kind: "external-compose",
    name: "sample",
    state: "running",
    health: "healthy",
    containers: [web],
  };
  let exported;
  await page.addInitScript(() => {
    window.EventSource = class extends EventTarget {
      static OPEN = 1;
      static CLOSED = 2;
      constructor(url) {
        super();
        this.readyState = 1;
        setTimeout(() => {
          this.onopen?.();
          if (url.includes("/logs")) window.logSource = this;
        }, 0);
      }
      close() {
        this.readyState = 2;
      }
    };
  });
  await page.route("**/api/**", (route) => {
    const path = new URL(route.request().url()).pathname;
    const json = (data) => route.fulfill({ json: data });
    if (path === "/api/bootstrap")
      return json({ authenticated: true, csrfToken: "test", username: "owner" });
    if (path === "/api/projects")
      return json({ projects: [project], collectedAt: new Date().toISOString() });
    if (path === "/api/jobs") return json([]);
    if (path.endsWith("/schedule"))
      return json({ eligible: false, enabled: false, time: "03:00", timezone: "UTC" });
    if (path.includes("/configuration"))
      return json({ available: false, files: [], variables: [] });
    if (path.startsWith("/api/containers/"))
      return json({ id: web.id, environment: [], ports: [], networks: [], mounts: [] });
    if (path.endsWith("/logs/export")) {
      if (route.request().method() === "POST") exported = route.request().postDataJSON().content;
      return json({ available: true, directory: "/srv/sample/logs/compose" });
    }
    return json({});
  });
  await page.goto("http://127.0.0.1:5173/");
  await page.locator('[data-project-id="compose:sample"] [aria-haspopup="dialog"]').click();
  await page.getByRole("tab", { name: "Logs", exact: true }).click();
  await page.waitForFunction(() => !!window.logSource);
  const drawer = page.locator("#project-drawer");
  const output = drawer.getByLabel("web log output");
  const search = drawer.getByLabel("Search logs");
  const button = (name) => page.getByRole("button", { name, exact: true });
  async function stream(start) {
    return page.evaluate(async (start) => {
      const frame = () => new Promise((resolve) => requestAnimationFrame(resolve));
      const begin = performance.now();
      for (let batch = 0; batch < 100; batch++) {
        for (let i = 0; i < 400; i++) {
          const text = "row-" + String(start + 400 * batch + i).padStart(6, "0");
          window.logSource.dispatchEvent(
            new MessageEvent("log", {
              data: JSON.stringify({ stream: "stdout", text, lineEnd: true }),
            }),
          );
        }
        await frame();
      }
      await frame();
      return Math.round(performance.now() - begin);
    }, start);
  }
  const first = await stream(0);
  await output.getByText("row-039999", { exact: true }).waitFor();
  await output.evaluate((el) => {
    el.scrollTop = 0;
  });
  await output.getByText("row-000000", { exact: true }).waitFor();
  await output.evaluate((el) => {
    el.scrollTop = el.scrollHeight / 2;
  });
  await output.getByText("row-020000", { exact: true }).waitFor();
  await search.fill("row-000002");
  await output.locator('mark[data-active="true"]').filter({ hasText: "row-000002" }).waitFor();
  await search.fill("row-03");
  const second = stream(40000);
  await drawer.getByText("1/2000+", { exact: true }).waitFor();
  const start = Date.now();
  await search.fill("row-035000");
  await output.locator('mark[data-active="true"]').filter({ hasText: "row-035000" }).waitFor();
  const searchTime = Date.now() - start;
  const elapsed = await second;
  const rendered = await output.locator("[data-log-row]").count();
  if (rendered === 0 || rendered > 180) throw Error("Rendered too many rows: " + rendered);
  await search.fill("row-000002");
  await drawer.getByText("No matches", { exact: true }).waitFor();
  await search.fill("row-07999");
  await drawer.getByText("1/10", { exact: true }).waitFor();
  await button("Previous log match").click();
  await output.locator('mark[data-active="true"][data-log-match="9"]').waitFor();
  await button("Export log").click();
  await button("Save log").click();
  await page.getByRole("dialog", { name: "Save current log?" }).waitFor({ state: "hidden" });
  const retained = Math.floor((8 * 1024 * 1024) / (128 + 2 * "row-000000".length));
  const expected = Array.from(
    { length: retained },
    (_, i) => "row-" + String(80000 - retained + i).padStart(6, "0") + "\n",
  ).join("");
  if (exported !== expected)
    throw Error("Window or export did not preserve the exact retained data");
  if (errors.length) throw Error(errors.join("\n"));
  console.log(
    "PASS: log window, 40000 lines each without/with search in " +
      first +
      "/" +
      elapsed +
      " ms, search in " +
      searchTime +
      " ms, " +
      rendered +
      " rendered, " +
      retained +
      " exported",
  );
};
