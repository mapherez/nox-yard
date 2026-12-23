import {
  useCallback,
  useEffect,
  useRef,
  useState,
  type ChangeEventHandler,
  type FormEvent,
} from "react";
import {
  deployManaged,
  getManagedJob,
  loadManagedSource,
  previewManaged,
  type ManagedJob,
  type ManagedPreview,
  type ManagedRequest,
  type ManagedSource,
  type ManagedSourceInput,
} from "./api";
import { operationStage } from "./OperationHistory";
import { useDrawerSwipe } from "./useDrawerSwipe";
import appStyles from "./App.module.css";
import styles from "./NewProjectDrawer.module.css";

type EnvRow = { id: string; key: string; value: string };
let nextEnvRowId = 0;

export function FileUploadField({
  id,
  label,
  accept,
  hint,
  filename,
  required = false,
  disabled,
  onChange,
}: {
  id: string;
  label: string;
  accept: string;
  hint: string;
  filename?: string;
  required?: boolean;
  disabled: boolean;
  onChange: ChangeEventHandler<HTMLInputElement>;
}) {
  return (
    <div className={styles.uploadField}>
      <label id={`${id}-label`} htmlFor={id}>
        {label}
      </label>
      <div className={styles.uploadControl}>
        <input
          className={styles.uploadInput}
          id={id}
          name={id}
          type="file"
          accept={accept}
          required={required}
          disabled={disabled}
          aria-labelledby={`${id}-label`}
          aria-describedby={`${id}-hint`}
          onChange={onChange}
        />
        <label className={styles.uploadTarget} htmlFor={id}>
          <i
            className={`ph-bold ${filename ? "ph-file-code" : "ph-upload-simple"}`}
            aria-hidden="true"
          />
          <span className={styles.uploadCopy}>
            <span className={styles.uploadFilename}>{filename || "Click to select a file"}</span>
            <span id={`${id}-hint`} className={styles.uploadHint}>
              {filename ? "Click to replace" : hint}
            </span>
          </span>
        </label>
      </div>
    </div>
  );
}

export function NewProjectDrawer({
  open,
  csrfToken,
  onClose,
  onChanged,
}: {
  open: boolean;
  csrfToken: string;
  onClose: () => void;
  onChanged: () => void;
}) {
  const drawer = useRef<HTMLDialogElement>(null);
  const modal = useRef<HTMLDialogElement>(null);
  const previewInvoker = useRef<HTMLElement | null>(null);
  const dismiss = useCallback(() => drawer.current?.close(), []);
  useDrawerSwipe(drawer, "right", open, dismiss);
  const [kind, setKind] = useState<ManagedSourceInput["kind"]>("url");
  const [url, setURL] = useState("");
  const [yaml, setYAML] = useState("");
  const [file, setFile] = useState<File | null>(null);
  const [input, setInput] = useState<ManagedSourceInput | null>(null);
  const [source, setSource] = useState<ManagedSource | null>(null);
  const [name, setName] = useState("");
  const [profiles, setProfiles] = useState("");
  const [variables, setVariables] = useState<Record<string, string>>({});
  const [envRows, setEnvRows] = useState<Record<string, EnvRow[]>>({});
  const [envUploads, setEnvUploads] = useState<
    Record<string, { filename: string; content: string }>
  >({});
  const [showValues, setShowValues] = useState(false);
  const [additionalFiles, setAdditionalFiles] = useState<Record<string, string>>({});
  const [mode, setMode] = useState<ManagedRequest["mode"]>("new");
  const [adoptionDir, setAdoptionDir] = useState("");
  const [adoptionDirty, setAdoptionDirty] = useState(false);
  const [review, setReview] = useState<{ preview: ManagedPreview; request: ManagedRequest } | null>(
    null,
  );
  const preview = review?.preview;
  const generation = useRef(0);
  const [job, setJob] = useState<ManagedJob | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    if (open && !drawer.current?.open) drawer.current?.showModal();
    if (!open) {
      if (drawer.current?.open) drawer.current.close();
      generation.current++;
      setBusy(false);
      setShowValues(false);
      setReview(null);
    }
  }, [open]);
  useEffect(() => {
    if (open && drawer.current?.open && preview && !modal.current?.open) modal.current?.showModal();
    if ((!open || !preview) && modal.current?.open) modal.current.close();
  }, [open, preview]);
  useEffect(() => {
    if (job?.status !== "running") return;
    let live = true;
    let pending = false;
    const timer = window.setInterval(() => {
      if (pending) return;
      pending = true;
      void getManagedJob(job.id)
        .then((next) => {
          if (live) {
            setError("");
            setJob(next);
            if (next.status !== "running") onChanged();
          }
        })
        .catch((cause: unknown) => {
          if (live)
            setError(cause instanceof Error ? cause.message : "Unable to read operation status.");
        })
        .finally(() => {
          pending = false;
        });
    }, 1500);
    return () => {
      live = false;
      window.clearInterval(timer);
    };
  }, [job, onChanged]);

  async function readSource(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (busy || job?.status === "running") return;
    const version = ++generation.current;
    setBusy(true);
    setError("");
    setSource(null);
    setInput(null);
    setJob(null);
    try {
      let next: ManagedSourceInput;
      if (kind === "url") next = { kind, url: url.trim() };
      else if (kind === "paste") next = { kind, yaml };
      else {
        if (!file) throw new Error("Choose a Compose file.");
        if (file.size > 1024 * 1024) throw new Error("Compose file exceeds 1 MiB.");
        next = {
          kind,
          filename: file.name,
          yaml: new TextDecoder("utf-8", { fatal: true }).decode(await file.arrayBuffer()),
        };
      }
      const loaded = await loadManagedSource(next, csrfToken);
      if (version !== generation.current || !drawer.current?.open) return;
      setSource({ ...loaded, variables: loaded.variables ?? [], envFiles: loaded.envFiles ?? [] });
      setProfiles("");
      setInput(next);
      setName(loaded.suggestedName || "");
      setVariables({});
      setEnvRows({});
      setEnvUploads({});
      setAdditionalFiles({});
      setShowValues(false);
      setMode("new");
      setAdoptionDir("");
      setAdoptionDirty(false);
    } catch (cause) {
      if (version === generation.current)
        setError(cause instanceof Error ? cause.message : "Unable to read source.");
    } finally {
      if (version === generation.current) setBusy(false);
    }
  }

  function providedEnvFiles(): Record<string, string> {
    const result: Record<string, string> = { ...additionalFiles };
    for (const file of source?.envFiles || []) {
      if (Object.hasOwn(result, file.path) && (envUploads[file.path] || envRows[file.path]?.length))
        throw Error(
          `The dependency ${file.path} was supplied twice. Remove one copy before validation.`,
        );
      if (envUploads[file.path]) {
        result[file.path] = envUploads[file.path].content;
        continue;
      }
      const rows = envRows[file.path] || [];
      if (!rows.length) continue;
      const used = new Set<string>();
      result[file.path] =
        rows
          .map((row) => {
            const key = row.key.trim();
            if (!/^[A-Za-z_][A-Za-z0-9_]*$/.test(key))
              throw new Error(`Enter a valid variable name for ${file.path}.`);
            if (used.has(key)) throw new Error(`Duplicate variable ${key} in ${file.path}.`);
            used.add(key);
            if (/[\r\n\0]/.test(row.value)) throw new Error(`Variable ${key} must be on one line.`);
            return `${key}='${row.value.replaceAll("'", "\\'")}'`;
          })
          .join("\n") + "\n";
    }
    return result;
  }

  function providedVariables(): Record<string, string> {
    return { ...variables };
  }

  function updateRow(path: string, id: string, field: "key" | "value", value: string) {
    setEnvRows((current) => ({
      ...current,
      [path]: (current[path] || []).map((row) =>
        row.id === id ? { ...row, [field]: value } : row,
      ),
    }));
  }

  async function uploadEnv(path: string, file: File | null) {
    if (!file || busy) return;
    const version = generation.current;
    setBusy(true);
    setError("");
    try {
      if (file.size > 1024 * 1024) throw new Error("Environment file exceeds 1 MiB.");
      const content = new TextDecoder("utf-8", { fatal: true }).decode(await file.arrayBuffer());
      if (version !== generation.current) return;
      setEnvUploads((current) => ({ ...current, [path]: { filename: file.name, content } }));
      setEnvRows((current) => ({ ...current, [path]: [] }));
    } catch (cause) {
      if (version === generation.current)
        setError(cause instanceof Error ? cause.message : "Unable to read environment file.");
    } finally {
      if (version === generation.current) setBusy(false);
    }
  }

  async function validate(nextMode: ManagedRequest["mode"] = mode, keepUnreferenced = false) {
    if (!input || busy || job?.status === "running") return;
    const version = ++generation.current;
    if (!modal.current?.open && document.activeElement instanceof HTMLElement)
      previewInvoker.current = document.activeElement;
    setBusy(true);
    setError("");
    setMode(nextMode);
    try {
      const request: ManagedRequest = {
        name: name.trim(),
        source: input,
        profiles: profiles.trim()
          ? profiles
              .split(",")
              .map((value) => value.trim())
              .filter(Boolean)
          : undefined,
        variables: providedVariables(),
        envFiles: providedEnvFiles(),
        mode: nextMode,
        ...(nextMode === "sync" && keepUnreferenced ? { keepUnreferenced } : {}),
        ...(nextMode === "adopt" && adoptionDir.trim() ? { projectDir: adoptionDir.trim() } : {}),
      };
      const next = await previewManaged(request, csrfToken);
      if (version !== generation.current || !drawer.current?.open) return;
      setReview({ preview: next, request });
      setAdoptionDirty(false);
      if (next.adoptionDir) setAdoptionDir(next.adoptionDir);
    } catch (cause) {
      if (version === generation.current)
        setError(cause instanceof Error ? cause.message : "Unable to validate project.");
    } finally {
      if (version === generation.current) setBusy(false);
    }
  }

  async function confirm() {
    if (busy || error || !review || !preview?.fingerprint || preview.mode !== mode || adoptionDirty)
      return;
    setBusy(true);
    setError("");
    try {
      const next = await deployManaged(
        {
          ...review.request,
          fingerprint: preview.fingerprint,
          ...(mode === "adopt" ? { projectDir: preview.projectDir } : {}),
        },
        csrfToken,
      );
      setJob(next);
      if (next.status !== "running") onChanged();
      setReview(null);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Unable to deploy project.");
      setReview(null);
    } finally {
      setBusy(false);
    }
  }

  const conflict =
    !!preview &&
    ((mode === "new" && (preview.duplicates.length > 0 || preview.externalMatch)) ||
      (mode === "copy" &&
        (preview.duplicates.length === 0 ||
          preview.externalMatch ||
          preview.duplicates.includes(name.trim()))) ||
      (mode === "sync" && !preview.duplicates.includes(name.trim())) ||
      (mode === "adopt" && !preview.externalMatch));

  return (
    <>
      <dialog
        ref={drawer}
        id="new-project-drawer"
        className={`${appStyles.settingsDrawer} ${appStyles.projectDrawer}`}
        aria-labelledby="new-project-title"
        onClose={onClose}
        onClick={(event) => {
          if (event.target === drawer.current) drawer.current.close();
        }}
      >
        <div className={appStyles.settingsBody}>
          <header className={appStyles.settingsHeader}>
            <div>
              <span className={appStyles.sectionLabel}>MANAGED COMPOSE</span>
              <h2 id="new-project-title">New Project</h2>
            </div>
            <button
              type="button"
              className={appStyles.closeButton}
              autoFocus
              onClick={() => drawer.current?.close()}
              aria-label="Close New Project"
            >
              <i className="ph-bold ph-x" aria-hidden="true" />
            </button>
          </header>
          <div className={`${appStyles.settingsContent} ${styles.content}`}>
            <p className={styles.intro}>
              Choose a Compose source, enter its variables, then review the project before
              deployment.
            </p>
            <form
              className={styles.form}
              onSubmit={(event) => {
                void readSource(event);
              }}
            >
              <ComposeSourceFields
                prefix="managed"
                kind={kind}
                url={url}
                yaml={yaml}
                file={file}
                busy={busy || job?.status === "running"}
                onKind={(value) => {
                  setKind(value);
                  setSource(null);
                  setFile(null);
                }}
                onURL={(value) => {
                  setURL(value);
                  setSource(null);
                }}
                onYAML={(value) => {
                  setYAML(value);
                  setSource(null);
                }}
                onFile={(value) => {
                  setFile(value);
                  setSource(null);
                }}
              />
              <button
                className={appStyles.primaryButton}
                type="submit"
                disabled={busy || job?.status === "running"}
              >
                Read source
              </button>
            </form>
            {source && !job && (
              <form
                className={styles.form}
                inert={busy}
                onSubmit={(event) => {
                  event.preventDefault();
                  void validate();
                }}
              >
                <div className={styles.loaded}>
                  <strong>Source loaded</strong>
                  <span>{source.filename || source.url || "Pasted YAML"}</span>
                </div>
                <div className={styles.field}>
                  <label htmlFor="managed-name">Project name</label>
                  <input
                    id="managed-name"
                    value={name}
                    required
                    pattern={"[a-z0-9][a-z0-9_\\-]{0,62}"}
                    onChange={(event) => setName(event.target.value)}
                  />
                </div>
                <div className={styles.field}>
                  <label htmlFor="managed-profiles">
                    Active profiles (optional, separated by commas)
                  </label>
                  <input
                    id="managed-profiles"
                    value={profiles}
                    onChange={(event) => setProfiles(event.target.value)}
                  />
                </div>
                {(source.variables.length > 0 || source.envFiles.length > 0) && (
                  <label className={styles.visibilityToggle}>
                    <input
                      type="checkbox"
                      checked={showValues}
                      onChange={(event) => setShowValues(event.target.checked)}
                    />{" "}
                    Show environment values
                  </label>
                )}
                {source.variables.length > 0 && (
                  <fieldset className={styles.envSection}>
                    <legend>Compose interpolation variables</legend>
                    <p className={styles.hint}>
                      When syncing, untouched fields keep the saved project values. Edit a field to
                      override its saved value.
                    </p>
                    {source.variables.map((variable) => (
                      <div className={styles.field} key={variable.name}>
                        <label htmlFor={`managed-var-${variable.name}`}>
                          {variable.name}
                          {variable.required ? " *" : ""}
                        </label>
                        <input
                          id={`managed-var-${variable.name}`}
                          type={showValues ? "text" : "password"}
                          value={variables[variable.name] ?? ""}
                          placeholder={variable.default}
                          autoComplete="off"
                          onChange={(event) =>
                            setVariables((current) => ({
                              ...current,
                              [variable.name]: event.target.value,
                            }))
                          }
                        />
                      </div>
                    ))}
                  </fieldset>
                )}
                {source.envFiles.map((envFile, index) => (
                  <fieldset className={styles.envSection} key={envFile.path}>
                    <legend>
                      Project dependency: <code>{envFile.path}</code>
                      {envFile.required ? " *" : " (optional)"}
                    </legend>
                    <p className={styles.hint}>
                      Load this dependency from your computer. For dotenv files you can also enter
                      variables below. Values are hidden by default.
                    </p>
                    <FileUploadField
                      id={`managed-env-file-${index}`}
                      label="Load project dependency"
                      accept=".env,.txt,.yaml,.yml,.json,text/plain"
                      hint=".env or .txt · Up to 1 MiB"
                      filename={envUploads[envFile.path]?.filename}
                      disabled={busy}
                      onChange={(event) => {
                        void uploadEnv(envFile.path, event.target.files?.[0] || null);
                        event.target.value = "";
                      }}
                    />
                    {envUploads[envFile.path] && (
                      <div className={styles.uploaded}>
                        <span>{envUploads[envFile.path].filename} loaded · values hidden</span>
                        <button
                          type="button"
                          onClick={() =>
                            setEnvUploads((current) => {
                              const next = { ...current };
                              delete next[envFile.path];
                              return next;
                            })
                          }
                        >
                          Remove file
                        </button>
                      </div>
                    )}
                    {!envUploads[envFile.path] && (
                      <>
                        {(envRows[envFile.path] || []).map((row) => (
                          <div className={styles.envRow} key={row.id}>
                            <div className={styles.field}>
                              <label htmlFor={`env-key-${row.id}`}>Variable name</label>
                              <input
                                id={`env-key-${row.id}`}
                                value={row.key}
                                required
                                pattern="[A-Za-z_][A-Za-z0-9_]*"
                                autoComplete="off"
                                onChange={(event) =>
                                  updateRow(envFile.path, row.id, "key", event.target.value)
                                }
                              />
                            </div>
                            <div className={styles.field}>
                              <label htmlFor={`env-value-${row.id}`}>Value</label>
                              <input
                                id={`env-value-${row.id}`}
                                type={showValues ? "text" : "password"}
                                value={row.value}
                                autoComplete="off"
                                onChange={(event) =>
                                  updateRow(envFile.path, row.id, "value", event.target.value)
                                }
                              />
                            </div>
                            <button
                              type="button"
                              className={styles.rowRemove}
                              onClick={() =>
                                setEnvRows((current) => ({
                                  ...current,
                                  [envFile.path]: (current[envFile.path] || []).filter(
                                    (item) => item.id !== row.id,
                                  ),
                                }))
                              }
                              aria-label={`Remove ${row.key || "variable"} from ${envFile.path}`}
                            >
                              Remove
                            </button>
                          </div>
                        ))}
                        <button
                          type="button"
                          className={styles.addVariable}
                          onClick={() =>
                            setEnvRows((current) => ({
                              ...current,
                              [envFile.path]: [
                                ...(current[envFile.path] || []),
                                { id: String(++nextEnvRowId), key: "", value: "" },
                              ],
                            }))
                          }
                        >
                          Add variable
                        </button>
                      </>
                    )}
                  </fieldset>
                ))}
                <AdditionalProjectFiles
                  files={additionalFiles}
                  onChange={setAdditionalFiles}
                  disabled={busy}
                  onError={setError}
                />
                <button className={appStyles.primaryButton} type="submit" disabled={busy}>
                  Validate and preview
                </button>
              </form>
            )}
            {job && (
              <div className={styles.loaded} role="status">
                <strong>{operationStage(job)}</strong>
                <span>
                  {job.operation} · {job.projectName}
                </span>
                {job.error && <p>{job.error}</p>}
              </div>
            )}
            {error && (
              <p className={appStyles.formError} role="alert">
                {error}
              </p>
            )}
          </div>
        </div>
      </dialog>
      <dialog
        ref={modal}
        className={styles.previewDialog}
        aria-labelledby="managed-preview-title"
        onClose={() => {
          setReview(null);
          if (drawer.current?.open) {
            const target = previewInvoker.current;
            if (target?.isConnected && !target.hasAttribute("disabled")) target.focus();
            else drawer.current.querySelector<HTMLButtonElement>("button")?.focus();
          }
        }}
        onCancel={(event) => {
          if (busy) event.preventDefault();
        }}
      >
        {preview && (
          <div className={styles.previewBody}>
            <h2 id="managed-preview-title">Review {preview.name}</h2>
            <p>
              {!preview.fingerprint
                ? "Select Sync to validate this source with the existing project's saved inputs."
                : mode === "adopt"
                  ? "Review the original directory and configuration. Adoption saves the source without restarting the existing containers. Existing files must match; they will not be overwritten."
                  : mode === "sync"
                    ? "Confirm these source changes to replace the existing project. Files are saved after verification. A failed replacement restores the previous version; application data writes and migrations cannot be undone. Back up application data before proceeding."
                    : "Docker Compose validated this project. Confirm to pull its images and deploy it."}
            </p>
            {preview.projectDir && (
              <p>
                Compose file: <code>{preview.projectDir}/compose.yml</code>
              </p>
            )}
            {(preview.duplicates.length > 0 || preview.externalMatch) && (
              <fieldset className={styles.sourceChoices} disabled={busy}>
                <legend>Existing project</legend>
                {preview.duplicates.length > 0 && (
                  <p>Source URL already used by: {preview.duplicates.join(", ")}.</p>
                )}
                {preview.externalMatch && (
                  <p>An external Compose project already uses this name.</p>
                )}
                {preview.duplicates.length > 0 && !preview.duplicates.includes(name.trim()) && (
                  <label>
                    <input
                      type="radio"
                      name="mode"
                      checked={mode === "copy"}
                      onChange={() => {
                        void validate("copy");
                      }}
                    />{" "}
                    Create a separate copy
                  </label>
                )}
                {preview.duplicates.includes(name.trim()) && (
                  <label>
                    <input
                      type="radio"
                      name="mode"
                      checked={mode === "sync"}
                      onChange={() => {
                        void validate("sync");
                      }}
                    />{" "}
                    Sync existing managed project
                  </label>
                )}
                {preview.externalMatch && (
                  <label>
                    <input
                      type="radio"
                      name="mode"
                      checked={mode === "adopt"}
                      onChange={() => {
                        setMode("adopt");
                        if (adoptionDir) void validate("adopt");
                      }}
                    />{" "}
                    Adopt existing external project
                  </label>
                )}
              </fieldset>
            )}
            {preview.externalMatch && mode === "adopt" && (
              <form
                className={styles.form}
                onSubmit={(event) => {
                  event.preventDefault();
                  void validate("adopt");
                }}
              >
                <div className={styles.field}>
                  <label htmlFor="adoption-directory">
                    Original project directory on the Docker host
                  </label>
                  <p id="adoption-directory-hint" className={styles.hint}>
                    Use the directory where the existing Compose file lives, so relative mounts keep
                    the same data.
                  </p>
                  <input
                    id="adoption-directory"
                    type="text"
                    value={adoptionDir}
                    required
                    disabled={busy}
                    autoComplete="off"
                    spellCheck={false}
                    aria-describedby="adoption-directory-hint"
                    onChange={(event) => {
                      setAdoptionDir(event.target.value);
                      setAdoptionDirty(true);
                    }}
                  />
                </div>
                <button type="submit" className={appStyles.primaryButton} disabled={busy}>
                  Review adoption
                </button>
              </form>
            )}
            {preview.mode === "sync" && (
              <label>
                <input
                  type="checkbox"
                  checked={review?.request.keepUnreferenced ?? false}
                  disabled={busy}
                  onChange={(event) => void validate("sync", event.target.checked)}
                />{" "}
                Keep files no longer referenced by the source
              </label>
            )}
            {preview.changes.length > 0 && (
              <section>
                <h3>Changes</h3>
                <ul>
                  {preview.changes.map((change) => (
                    <li key={change}>{change}</li>
                  ))}
                </ul>
              </section>
            )}
            {preview.fingerprint && (
              <>
                {" "}
                <section>
                  <h3>Services and images</h3>
                  {preview.services.map((service) => (
                    <div className={styles.service} key={service.name}>
                      <strong>{service.name}</strong>
                      <code>{service.image}</code>
                      {service.ports.length > 0 && <p>Ports: {service.ports.join(", ")}</p>}
                      {service.volumes.length > 0 && <p>Mounts: {service.volumes.join(", ")}</p>}
                      {service.networks.length > 0 && (
                        <p>Networks: {service.networks.join(", ")}</p>
                      )}
                    </div>
                  ))}
                </section>
                <p>Volumes: {preview.volumes.join(", ") || "none"}</p>
                <p>Networks: {preview.networks.join(", ") || "default"}</p>
                {preview.envFiles.length > 0 && (
                  <p>Environment files: {preview.envFiles.join(", ")} (values hidden)</p>
                )}
              </>
            )}
            {error && (
              <p className={appStyles.formError} role="alert">
                {error}
              </p>
            )}
            <div className={styles.previewActions}>
              <button type="button" onClick={() => setReview(null)} disabled={busy}>
                Cancel
              </button>
              <button
                type="button"
                className={appStyles.primaryButton}
                disabled={
                  busy ||
                  !!error ||
                  !preview.fingerprint ||
                  conflict ||
                  preview.mode !== mode ||
                  adoptionDirty
                }
                onClick={() => {
                  void confirm();
                }}
              >
                {mode === "adopt" ? "Confirm adoption" : "Confirm deployment"}
              </button>
            </div>
          </div>
        )}
      </dialog>
    </>
  );
}

export function ComposeSourceFields({
  prefix,
  kind,
  url,
  yaml,
  file,
  busy,
  onKind,
  onURL,
  onYAML,
  onFile,
}: {
  prefix: string;
  kind: ManagedSourceInput["kind"];
  url: string;
  yaml: string;
  file: File | null;
  busy: boolean;
  onKind: (kind: ManagedSourceInput["kind"]) => void;
  onURL: (value: string) => void;
  onYAML: (value: string) => void;
  onFile: (file: File | null) => void;
}) {
  return (
    <>
      <fieldset className={styles.sourceChoices} disabled={busy}>
        <legend>Source</legend>
        {(
          [
            ["url", "HTTPS URL"],
            ["paste", "Paste YAML"],
            ["upload", "Upload file"],
          ] as const
        ).map(([value, label]) => (
          <label key={value}>
            <input
              type="radio"
              name={`${prefix}-kind`}
              checked={kind === value}
              onChange={() => onKind(value)}
            />
            {label}
          </label>
        ))}
      </fieldset>
      {kind === "url" && (
        <div className={styles.field}>
          <label htmlFor={`${prefix}-url`}>Public HTTPS URL</label>
          <input
            id={`${prefix}-url`}
            type="url"
            value={url}
            required
            disabled={busy}
            onChange={(event) => onURL(event.target.value)}
          />
        </div>
      )}
      {kind === "paste" && (
        <div className={styles.field}>
          <label htmlFor={`${prefix}-yaml`}>Compose YAML</label>
          <textarea
            id={`${prefix}-yaml`}
            rows={12}
            value={yaml}
            required
            disabled={busy}
            spellCheck={false}
            onChange={(event) => onYAML(event.target.value)}
          />
        </div>
      )}
      {kind === "upload" && (
        <FileUploadField
          id={`${prefix}-file`}
          label="Compose file"
          accept=".yaml,.yml,text/yaml"
          hint=".yaml or .yml · Up to 1 MiB"
          filename={file?.name}
          required
          disabled={busy}
          onChange={(event) => onFile(event.target.files?.[0] || null)}
        />
      )}
    </>
  );
}

export function AdditionalProjectFiles({
  files,
  onChange,
  disabled,
  onError,
}: {
  files: Record<string, string>;
  onChange: (value: Record<string, string>) => void;
  disabled: boolean;
  onError: (error: string) => void;
}) {
  const [path, setPath] = useState("");
  const generation = useRef(0);
  const latest = useRef({ files, disabled });
  latest.current = { files, disabled };
  useEffect(
    () => () => {
      generation.current++;
    },
    [],
  );
  return (
    <fieldset className={styles.envSection}>
      <legend>Additional project files</legend>
      <p className={styles.hint}>
        Upload local dependencies used by include, extends, configs, secrets or env_file. Paths are
        relative to the project directory; no remote dependencies are fetched.
      </p>
      <div className={styles.field}>
        <label htmlFor="additional-project-path">Project-relative path</label>
        <input
          id="additional-project-path"
          value={path}
          placeholder="parts/settings.yaml"
          disabled={disabled}
          onChange={(event) => setPath(event.target.value)}
        />
      </div>
      <FileUploadField
        id="additional-project-upload"
        label="Upload project dependency"
        accept=".env,.txt,.yaml,.yml,.json,text/plain"
        hint="UTF-8 · Up to 1 MiB"
        disabled={disabled}
        onChange={(event) => {
          const file = event.target.files?.[0];
          if (!file) return;
          const version = generation.current,
            name = path.trim() || file.name;
          if (
            name.split("/").some((part) => !part || part === "." || part === "..") ||
            name.includes("\\")
          ) {
            onError("Use a project-relative path without empty or relative segments.");
            event.target.value = "";
            return;
          }
          if (Object.hasOwn(files, name)) {
            onError(`The dependency ${name} was already uploaded. Remove it before replacing it.`);
            event.target.value = "";
            return;
          }
          if (file.size > 1024 * 1024) {
            onError("Project dependency exceeds 1 MiB.");
            return;
          }
          void file
            .arrayBuffer()
            .then((value) => {
              if (version === generation.current && !latest.current.disabled)
                onChange({
                  ...latest.current.files,
                  [name]: new TextDecoder("utf-8", { fatal: true }).decode(value),
                });
            })
            .catch(() => {
              if (version === generation.current)
                onError("Project dependencies must contain UTF-8 text.");
            });
          event.target.value = "";
        }}
      />
      {Object.keys(files).map((name) => (
        <div className={styles.uploaded} key={name}>
          <code>{name}</code>
          <button
            type="button"
            disabled={disabled}
            onClick={() => {
              const next = { ...files };
              delete next[name];
              onChange(next);
            }}
          >
            Remove file
          </button>
        </div>
      ))}
    </fieldset>
  );
}
