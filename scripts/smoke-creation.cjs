/* Review only the latest source and retain the job through transient failures. */
async (page) => {
  page.setDefaultTimeout(7500);
  const errors = [],
    previews = [];
  page.on("pageerror", (error) => errors.push(error.message));
  let release,
    submitted,
    polls = 0;
  const delayed = new Promise((resolve) => {
    release = resolve;
  });
  const job = {
    id: "test-job",
    projectName: "demo",
    operation: "new",
    status: "running",
    stage: "pulling",
  };
  await page.route("**/api/**", async (route) => {
    const path = new URL(route.request().url()).pathname;
    const json = (data, status = 200) => route.fulfill({ json: data, status });
    if (path === "/api/bootstrap")
      return json({ authenticated: true, csrfToken: "test", username: "owner" });
    if (path === "/api/projects")
      return json({ projects: [], collectedAt: new Date().toISOString() });
    if (path === "/api/projects/events")
      return route.fulfill({ contentType: "text/event-stream", body: ": keepalive\n\n" });
    if (path === "/api/machine") return json({ error: "Disabled" }, 503);
    if (path === "/api/managed/source") {
      const { yaml = "services: {}", url } = route.request().postDataJSON();
      return json({
        yaml,
        suggestedName: url ? "saved" : "demo",
        variables: yaml.startsWith("include") ? null : [{ name: "TOKEN" }],
        envFiles: yaml.startsWith("include") ? [{ path: "stack.yml", required: true }] : [],
      });
    }
    if (path === "/api/managed/preview") {
      const input = route.request().postDataJSON();
      previews.push(input);
      if (previews.length === 1) await delayed;
      return json({
        name: input.name,
        mode: input.mode,
        duplicates: input.name === "saved" ? ["saved"] : [],
        changes:
          input.mode === "sync"
            ? [
                input.keepUnreferenced
                  ? "Keep unreferenced host file: old.env"
                  : "Remove host file: old.env",
              ]
            : [],
        services: [],
        volumes: [],
        networks: [],
        envFiles: [],
        fingerprint: input.name === "saved" && input.mode === "new" ? "" : "a".repeat(64),
      });
    }
    if (path === "/api/managed/deploy") {
      submitted = route.request().postDataJSON();
      return json(job);
    }
    if (path === "/api/managed/jobs/test-job")
      return ++polls === 1
        ? json({ error: "Temporary read error" }, 503)
        : json({ ...job, status: "succeeded", stage: "completed" });
    return json({});
  });
  const button = (name) => page.getByRole("button", { name, exact: true });
  const drawer = page.locator("#new-project-drawer");
  const open = () => button("New Project").click();
  const read = button("Read source");
  const validate = button("Validate and preview");
  const source = drawer.locator("textarea");
  const profiles = page.locator("#managed-profiles");
  const upload = (id, content) =>
    page.locator("#" + id).evaluate((element, text) => {
      const files = new DataTransfer();
      files.items.add(new File([text], "stack.yml", { type: "text/plain" }));
      element.files = files.files;
      element.dispatchEvent(new Event("change", { bubbles: true }));
    }, content);
  await page.goto("http://127.0.0.1:5173/");
  await open();
  await page.getByLabel("Paste YAML").check();
  await source.fill("services:\n  web: {image: alpine}\n");
  await read.click();
  await profiles.fill("debug");
  const token = page.locator("#managed-var-TOKEN");
  await token.fill("first");
  for (const escape of [true, false]) {
    await page.getByLabel("Show environment values").check();
    if (escape) await page.keyboard.press("Escape");
    else await button("Close New Project").click();
    await open();
    if ((await token.getAttribute("type")) !== "password" || (await token.inputValue()) !== "first")
      throw Error("Values exposed or draft lost on reopen");
  }
  await source.fill("include: [stack.yml]\n");
  await read.click();
  await page.locator("#managed-env-file-0").waitFor({ state: "attached" });
  if ((await profiles.inputValue()) !== "") throw Error("Inherited stale profiles");
  const dependency = "services:\n  worker: {image: alpine}\n";
  await upload("managed-env-file-0", dependency);
  await drawer.getByText(/stack.yml loaded/).waitFor();
  await upload("additional-project-upload", "other content");
  await drawer.getByRole("button", { name: "Remove file", exact: true }).nth(1).waitFor();
  await validate.click();
  await drawer.getByText(/supplied twice/).waitFor();
  if (previews.length) throw Error("Duplicate dependency submitted");
  await drawer.getByRole("button", { name: "Remove file", exact: true }).last().click();
  const sent = page.waitForRequest("**/managed/preview"),
    response = page.waitForResponse("**/managed/preview");
  await validate.click();
  await sent;
  await button("Close New Project").click();
  await open();
  await page.locator("#managed-name").fill("second");
  release();
  await (await response).finished();
  await validate.click();
  await page.getByRole("heading", { name: "Review second" }).waitFor();
  if (
    previews.length !== 2 ||
    previews[1].envFiles["stack.yml"] !== dependency ||
    previews[1].profiles
  )
    throw Error("Review used stale inputs");
  await button("Confirm deployment").click();
  await drawer.getByText("Pulling images", { exact: true }).waitFor();
  if (
    submitted.name !== "second" ||
    submitted.envFiles["stack.yml"] !== dependency ||
    submitted.fingerprint !== "a".repeat(64)
  )
    throw Error("Submission changed reviewed inputs");
  await drawer.getByText("Temporary read error", { exact: true }).waitFor();
  if (!(await read.isDisabled())) throw Error("An active job could be detached");
  await drawer.getByText("Completed", { exact: true }).waitFor();
  if ((await read.isDisabled()) || (await drawer.getByText("Temporary read error").count()))
    throw Error("Job did not recover");
  await page.getByLabel("HTTPS URL", { exact: true }).check();
  await page.getByLabel("Public HTTPS URL").fill("https://example.test/stack.yml");
  await read.click();
  await validate.click();
  await page.getByText(/Select Sync to validate/).waitFor();
  if (!(await button("Confirm deployment").isDisabled()))
    throw Error("Discovery allowed submission");
  await page.getByLabel("Sync existing managed project").check();
  await page.getByText("Remove host file: old.env").waitFor();
  await page.getByLabel("Keep files no longer referenced by the source").click();
  await page.getByText("Keep unreferenced host file: old.env").waitFor();
  if (!previews.at(-1).keepUnreferenced || previews.at(-1).mode !== "sync")
    throw Error("File retention not reviewed");
  await button("Cancel").click();
  if (submitted.name !== "second") throw Error("Canceled sync submitted");
  if (errors.length) throw Error(errors.join("\n"));
  console.log(
    "PASS: source lifetime, deferred includes, duplicate files, closed previews interrupted job polling and sync retention",
  );
};
