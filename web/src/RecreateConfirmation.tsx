import { useEffect, useState } from "react";
import { previewRecreate, submitRecreate, type RecreatePreview } from "./api";
import styles from "./App.module.css";
import { ConfirmationDialog } from "./ConfirmationDialog";

export type RecreateTarget = {
  id: string;
  name: string;
  service?: string;
  operation: "update" | "recreate";
};

export function RecreateConfirmation({
  target,
  csrfToken,
  onClose,
  onAccepted,
}: {
  target: RecreateTarget | null;
  csrfToken: string;
  onClose: () => void;
  onAccepted: () => void;
}) {
  const [preview, setPreview] = useState<RecreatePreview | null>(null);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [revision, setRevision] = useState(0);
  useEffect(() => {
    if (!target) return;
    let current = true;
    setPreview(null);
    setError("");
    setLoading(true);
    void previewRecreate(target.id, target.operation, csrfToken, target.service)
      .then((result) => {
        if (current) setPreview(result);
      })
      .catch((cause: unknown) => {
        if (current)
          setError(cause instanceof Error ? cause.message : "Unable to assess this target.");
      })
      .finally(() => {
        if (current) setLoading(false);
      });
    return () => {
      current = false;
    };
  }, [target, csrfToken, revision]);
  async function submit() {
    if (!target || !preview || submitting) return;
    setSubmitting(true);
    setError("");
    try {
      await submitRecreate(
        target.id,
        target.operation,
        preview.fingerprint,
        csrfToken,
        target.service,
      );
      onAccepted();
      onClose();
    } catch (cause) {
      setPreview(null);
      setError(cause instanceof Error ? cause.message : "Unable to submit replacement.");
    } finally {
      setSubmitting(false);
    }
  }
  return (
    <ConfirmationDialog
      open={Boolean(target)}
      title={
        target?.operation === "update"
          ? "Update images?"
          : target?.service
            ? "Recreate service?"
            : "Recreate containers?"
      }
      onClose={onClose}
      busy={submitting}
      actions={
        <>
          <button
            type="button"
            className={styles.inspectButton}
            autoFocus
            disabled={submitting}
            onClick={onClose}
          >
            Cancel
          </button>
          {error && (
            <button
              type="button"
              className={styles.inspectButton}
              disabled={loading || submitting}
              onClick={() => setRevision((value) => value + 1)}
            >
              Review again
            </button>
          )}
          {preview && (
            <button
              type="button"
              className={styles.inspectButton}
              disabled={loading || submitting}
              onClick={() => {
                void submit();
              }}
            >
              {submitting
                ? "Submitting…"
                : target?.operation === "update"
                  ? "Confirm update"
                  : "Confirm recreate"}
            </button>
          )}
        </>
      }
    >
      {target && (
        <>
          <p>
            <strong>
              {target.name}
              {target.service ? ` / ${target.service}` : ""}
            </strong>
          </p>
          {target.service && (
            <p>
              Only service <strong>{target.service}</strong> and its replicas will be recreated.
              Other services and dependencies will not be restarted or recreated.
            </p>
          )}
          <p>
            {target.operation === "update"
              ? "Pulls images and applies changed configuration."
              : "Reads the current Compose and environment files and recreates using local images. No images are pulled or built. When project files are unavailable, the existing container configuration is used."}{" "}
            Running/stopped states and persistent data are preserved.
          </p>
          <p>
            Failed replacements attempt to restore the previous container configuration and images.
            Named volumes and binds remain. Writable container layers and temporary files are not
            copied; rollback cannot undo application data writes or migrations. Automatically
            assigned network addresses may change.
          </p>
          {loading && <p role="status">Assessing configuration and dependencies…</p>}
          {error && (
            <p className={styles.inventoryError} role="alert">
              {error}
            </p>
          )}
          {preview && (
            <>
              {preview.services?.length ? (
                <>
                  <p>Affected services</p>
                  <ul className={styles.removalList} aria-label="Affected services">
                    {preview.services.map((plan) => (
                      <li key={plan.name} className={styles.removalItem}>
                        <strong>
                          {plan.name}
                          {plan.current === 0 && " · New service"}
                        </strong>
                        <code>{plan.image}</code>
                        {plan.imageID && (
                          <code>
                            {plan.platform} · {plan.imageID}
                          </code>
                        )}
                        <p>
                          {plan.current !== plan.replicas && <>{plan.current} → </>}
                          {plan.replicas} {plan.replicas === 1 ? "replica" : "replicas"} ·{" "}
                          {!plan.start
                            ? "Keep stopped"
                            : plan.oneShot
                              ? "Run to completion"
                              : "Start"}
                        </p>
                      </li>
                    ))}
                  </ul>
                  {preview.items.length > 0 && <p>Current containers</p>}
                </>
              ) : (
                <p>Affected containers · {[...new Set(preview.order)].join(", ")}</p>
              )}
              <ul className={styles.removalList} aria-label="Containers to preserve">
                {preview.items.map((item) => (
                  <li key={item.id} className={styles.removalItem}>
                    <strong>{item.name}</strong>
                    <code>{item.image}</code>
                    <p>
                      {item.running ? "Running" : "Stopped"} · preserves {item.preserved.join(", ")}
                      . Environment values are hidden.
                    </p>
                  </li>
                ))}
              </ul>
            </>
          )}
        </>
      )}
    </ConfirmationDialog>
  );
}
