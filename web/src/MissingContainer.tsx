import type { Project } from "./api";
import styles from "./App.module.css";

// A removed target cannot silently transfer a console session to a sibling.
export function MissingContainer({
  project,
  onSelect,
}: {
  project: Project;
  onSelect: (id: string) => void;
}) {
  return (
    <section>
      <p role="status" className={styles.detailSummary}>
        The selected container is no longer available.
      </p>
      {project.containers.length > 0 && (
        <label className={styles.logsSelector}>
          Container
          <select value="" onChange={(event) => onSelect(event.target.value)}>
            <option value="" disabled>
              Choose a container
            </option>
            {project.containers.map((item) => (
              <option key={item.id} value={item.id}>
                {item.name} · {item.state}
              </option>
            ))}
          </select>
        </label>
      )}
    </section>
  );
}
