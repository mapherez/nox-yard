/* Regressions for target identity, stale inventory and interrupted streams. */
async (page) => {
  page.setDefaultTimeout(5000);
  const errors = [],
    sockets = [],
    pulls = [],
    live = [];
  page.on("pageerror", (error) => errors.push(error.message));
  const metrics = {
    cpuPercent: 1,
    memoryBytes: 20000,
    networkRxBytes: 10,
    networkTxBytes: 30,
    uptimeSeconds: 900,
  };
  const container = (key, service, state = "running") => ({
    ...metrics,
    id: key.repeat(64),
    name: service + "-1",
    service,
    image: "example/" + service + ":v1",
    state,
    health: state === "running" ? "healthy" : "none",
  });
  const web = container("a", "web"),
    db = container("b", "db"),
    job = container("c", "job", "exited");
  const noShell = { ...container("e", "minimal"), terminalAvailable: false };
  const sample = {
    ...metrics,
    id: "compose:sample",
    name: "sample",
    kind: "external-compose",
    state: "partial",
    health: "healthy",
    containers: [web, db, job, noShell],
  };
  const other = {
    ...sample,
    id: "compose:other",
    name: "other",
    containers: [container("d", "worker")],
  };
  let projects = [sample, other],
    unavailable = false,
    historyCount = 0;
  let finishRestart;
  const delayRestart = new Promise((resolve) => {
    finishRestart = resolve;
  });
  await page.routeWebSocket("**/terminal", (ws) => {
    sockets.push(ws.url());
    ws.onMessage((input) => {
      if (typeof input === "string" && JSON.parse(input).type === "open")
        ws.send(JSON.stringify({ type: "ready" }));
    });
  });
  await page.route("**/api/**", async (route) => {
    const path = decodeURIComponent(new URL(route.request().url()).pathname);
    const json = (data, status = 200) => route.fulfill({ json: data, status });
    if (path === "/api/bootstrap")
      return json({ authenticated: true, csrfToken: "test", username: "owner" });
    if (path === "/api/projects/events")
      return route.fulfill({ contentType: "text/event-stream", body: ": keepalive\n\n" });
    if (path === "/api/projects")
      return unavailable
        ? json({ error: "Docker unavailable" }, 503)
        : json({ projects, collectedAt: new Date().toISOString() });
    if (path === "/api/jobs") return json([]);
    if (path === "/api/machine") return json({ error: "Disabled" }, 503);
    if (path.endsWith("/schedule"))
      return json({
        eligible: true,
        enabled: true,
        time: "03:00",
        timezone: "Local",
        nextAt: 1798047200,
      });
    if (path.endsWith("/pull")) {
      pulls.push(path);
      return json({ succeeded: 1, failed: 0, images: ["web"] });
    }
    if (path.endsWith("/actions")) {
      await delayRestart;
      return json({ succeeded: 2, skipped: 0, failed: 0 });
    }
    if (path.endsWith("/logs/export")) return json({ available: true });
    if (path.endsWith("/logs/history"))
      return ++historyCount === 1
        ? json({
            lines: [
              { stream: "stdout", text: "audit-fí", lineEnd: false },
              { stream: "stdout", text: "xture", continuation: true, lineEnd: true },
              { stream: "stdout", text: "other", lineEnd: false },
              { stream: "stderr", text: "stream", continuation: true, lineEnd: true },
            ],
            next: "cursor1",
          })
        : json({ error: "History unavailable" }, 503);
    if (path.endsWith("/logs")) {
      live.push(path);
      if (live.length < 3)
        return json({ error: "Cannot read logs" }, live.length === 1 ? 503 : 404);
      return route.fulfill({
        contentType: "text/event-stream",
        body: 'event: log\ndata: {"text":"live again","stream":"stdout"}\n\nevent: end\ndata: {}\n\n',
      });
    }
    if (path.startsWith("/api/containers/"))
      return json({ id: path.split("/")[3], environment: [], ports: [], networks: [], mounts: [] });
    return json({});
  });
  const button = (name) => page.getByRole("button", { name, exact: true });
  const drawer = page.locator("#project-drawer");
  const tab = (name) => page.getByRole("tab", { name }).click();
  const open = (name) =>
    page.locator('[data-project-id="compose:' + name + '"] [aria-haspopup="dialog"]').click();
  const refresh = () => page.evaluate(() => document.dispatchEvent(new Event("visibilitychange")));
  await page.goto("http://127.0.0.1:5173/");
  await open("sample");
  await drawer.getByText(/GMT/).first().waitFor();
  const time = drawer.locator('input[type="time"]');
  await time.fill("17:45");
  await drawer.getByText("web-1", { exact: true }).click();
  await button("No").click();
  if ((await time.inputValue()) !== "17:45") throw Error("Schedule edit lost");
  await drawer.getByText("web-1", { exact: true }).click();
  await button("Yes").click();
  await drawer.locator('summary[aria-label="More actions"]').click();
  await button("Pull").click();
  await drawer.getByText(/Pulled 1 image/).waitFor();
  if (pulls.join() !== "/api/containers/" + web.id + "/pull")
    throw Error("Container pull escaped the service");
  await button("Back to project").click();
  await drawer.getByText("minimal-1", { exact: true }).click();
  await tab("Terminal");
  await drawer.getByText(/this container has no/).waitFor();
  await tab("Details");
  await button("Back to project").click();
  await drawer.getByText("job-1", { exact: true }).click();
  await tab("Terminal");
  await drawer.getByText(/Start this container/).waitFor();
  const selector = drawer.getByRole("combobox", { name: /^Container/ });
  if (sockets.length || (await selector.inputValue()) !== job.id)
    throw Error("Shell silently changed target");
  await selector.selectOption(web.id);
  await drawer.getByText("Connected", { exact: true }).waitFor();
  sample.containers = [db, job];
  await refresh();
  await drawer.getByText(/selected container is no longer/).waitFor();
  if (sockets.length !== 1 || !sockets[0].includes(web.id))
    throw Error("Wrong socket after removal");
  await selector.selectOption(db.id);
  await drawer.getByText("Connected", { exact: true }).waitFor();
  if (sockets.length !== 2 || !sockets[1].includes(db.id))
    throw Error("Explicit terminal selection failed");
  await tab("Logs");
  await drawer.getByText("Disconnected", { exact: true }).waitFor();
  if (!live[0].includes(db.id)) throw Error("Logs did not follow explicit selection");
  sample.containers = [web, job];
  await refresh();
  await drawer.getByText(/selected container is no longer/).waitFor();
  if (live.length !== 1) throw Error("Logs switched silently");
  await selector.selectOption(web.id);
  await drawer.getByText("Disconnected", { exact: true }).waitFor();
  await button("Reconnect logs").click();
  await drawer.getByText("Stream ended", { exact: true }).waitFor();
  const output = drawer.getByLabel("web log output");
  await output.filter({ hasText: "live again" }).waitFor();
  await button("Load history").click();
  await output.filter({ hasText: "audit-fíxture" }).waitFor();
  if (await button("Reconnect logs").count()) throw Error("Live control available in history");
  const search = drawer.getByLabel("Search logs");
  await search.fill("audit-fíxture");
  await output.locator("mark").waitFor();
  for (const query of ["xtureother", "otherstream"]) {
    await search.fill(query);
    await drawer.getByText("No matches", { exact: true }).waitFor();
  }
  await search.fill("");
  await drawer.getByRole("combobox", { name: /^History/ }).selectOption("1h");
  await button("Load history").click();
  await drawer.getByText("History unavailable", { exact: true }).waitFor();
  if (
    (await output.innerText()).includes("audit") ||
    !(await button("Export log").isDisabled()) ||
    !(await button("Next page").isDisabled())
  )
    throw Error("Stale history survived failed read");
  await button("Live logs").click();
  await output.filter({ hasText: "live again" }).waitFor();
  if (live.length !== 4 || !(await drawer.getByLabel("Follow output").isChecked()))
    throw Error("Live preference or request count changed");
  await tab("Details");
  await button("Back to project").click();
  unavailable = true;
  await refresh();
  await button("Refresh inventory").waitFor();
  if (!(await button("Stop sample").isDisabled())) throw Error("Stale inventory allowed stop");
  unavailable = false;
  projects = [other];
  await button("Refresh inventory").click();
  await drawer.getByText(/project is missing/).waitFor();
  if (!(await button("Restart sample").isDisabled()))
    throw Error("Missing project allowed restart");
  projects = [sample, other];
  await button("Refresh inventory").click();
  await button("Restart sample").click();
  const started = page.waitForRequest("**/actions"),
    response = page.waitForResponse("**/actions");
  await button("Confirm restart").click();
  await started;
  await button("Close project details").click();
  await open("other");
  finishRestart();
  await (await response).finished();
  await drawer.getByText("worker-1", { exact: true }).waitFor();
  if ((await drawer.innerText()).includes("containers restarted"))
    throw Error("Previous project updated this drawer");
  if (errors.length) throw Error(errors.join("\n"));
  console.log(
    "PASS: explicit terminal, pull and log targets, history, schedule and inventory changes",
  );
};
