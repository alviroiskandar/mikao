import { Trash2, X } from "lucide-react";
import { Problem } from "../Form";
import type { DraftFile } from "./draft";
import type { Upload } from "./uploads";

interface Props {
  files: DraftFile[];
  uploads: Upload[];
  /** How many characters a description may have. */
  descriptionLimit: number;
  /** Whether each file has a mark for being sensitive. */
  marksEach: boolean;
  /** Whether a file stays on the server if no note has it. */
  keeps: boolean;
  change: (files: DraftFile[]) => void;
  /** Cancels an upload. */
  remove: (id: number) => void;
}

/** The files of a note that is being written, and those on their way. */
export function AttachmentList({
  files,
  uploads,
  descriptionLimit,
  marksEach,
  keeps,
  change,
  remove,
}: Props) {
  if (files.length + uploads.length === 0) return null;
  const update = (index: number, changes: Partial<DraftFile>) =>
    change(files.map((f, i) => (i === index ? { ...f, ...changes } : f)));
  return (
    <ul aria-label="Attached files">
      {files.map(({ file, description, sensitive }, index) => (
        <li key={file.id} className="attachment">
          <bdi>{file.name}</bdi>
          <label className="field">
            <span>Description, for those who cannot see it</span>
            <textarea
              rows={2}
              value={description}
              maxLength={descriptionLimit || undefined}
              onChange={(event) =>
                update(index, { description: event.target.value })
              }
            />
          </label>
          <div className="actions">
            {marksEach && (
              <label className="switch">
                <input
                  type="checkbox"
                  checked={sensitive}
                  onChange={(event) =>
                    update(index, { sensitive: event.target.checked })
                  }
                />
                Sensitive
              </label>
            )}
            <button
              type="button"
              aria-label={`Remove ${file.name}`}
              title={
                keeps
                  ? "It stays in the drive of the account."
                  : "The server deletes it after about a day."
              }
              onClick={() => change(files.toSpliced(index, 1))}
            >
              <Trash2 />
              Remove
            </button>
          </div>
        </li>
      ))}
      {uploads.map(({ id, name, part, error }) => (
        <li key={id} className="attachment">
          <bdi>{name}</bdi>
          {error ? (
            <Problem text={error} />
          ) : (
            <>
              <progress
                aria-label={`Upload of ${name}`}
                {...(part !== null && { value: part })}
              />
              <span className="muted">
                {part === null
                  ? "Waits for the files before it"
                  : part < 1
                    ? `${Math.floor(part * 100)}%`
                    : "The server is processing it"}
              </span>
            </>
          )}
          <button
            type="button"
            aria-label={`${error ? "Remove" : "Cancel"} ${name}`}
            onClick={() => remove(id)}
          >
            {error ? <Trash2 /> : <X />}
            {error ? "Remove" : "Cancel"}
          </button>
        </li>
      ))}
    </ul>
  );
}
