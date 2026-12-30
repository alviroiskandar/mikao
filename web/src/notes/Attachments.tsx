import { Check, CircleAlert, FileText, Film, Music, X } from "lucide-react";
import { useId, useState } from "react";

import "./attachments.css";
import { fileName, wordOf } from "./files";
import { FileDialog } from "./photo/FileDialog";
import { Shown } from "./photo/Shown";
import type { Attachment, Attachments } from "./useAttachments";

interface Props {
  attachments: Attachments;
  /** How many characters a description may have. */
  descriptionLimit: number;
  /** Whether each file has a mark for being sensitive. */
  marksEach: boolean;
  /** Whether all files are sensitive, where there is one mark for them. */
  sensitive: boolean;
  /** Whether a file stays on the server if no note has it. */
  keeps: boolean;
}

/** The files of a note that is being written, and those on their way. */
export function AttachmentList(props: Props) {
  const { attachments, marksEach, sensitive, keeps } = props;
  const { all } = attachments;
  const [open, setOpen] = useState("");
  if (all.length === 0) return null;
  const opened = all.find(({ key }) => key === open);
  return (
    <>
      <ul className="thumbs" aria-label="Attached files">
        {all.map((one) => (
          <Thumb
            key={one.key}
            one={one}
            covered={marksEach ? one.sensitive : sensitive}
            keeps={keeps}
            open={() => setOpen(one.key)}
            remove={() => attachments.remove(one.key)}
          />
        ))}
      </ul>
      {all
        .filter(({ problem }) => problem !== "")
        .map(({ key, name, problem, cropping }) => (
          <div key={key} className="with-sign problem" role="alert">
            <CircleAlert />
            <div>
              <p>
                <bdi>{fileName({ name })}</bdi> was not{" "}
                {cropping ? "cropped" : "uploaded"}. {problem}
              </p>
              {cropping && (
                <button
                  type="button"
                  onClick={() => attachments.keepAsItIs(key)}
                >
                  Keep it as it is
                </button>
              )}
            </div>
          </div>
        ))}
      {opened && (
        <FileDialog {...props} one={opened} close={() => setOpen("")} />
      )}
    </>
  );
}

interface ThumbProps {
  one: Attachment;
  covered: boolean;
  keeps: boolean;
  open: () => void;
  remove: () => void;
}

function Thumb({ one, covered, keeps, open, remove }: ThumbProps) {
  const { description, upload, problem } = one;
  const id = useId();
  const name = fileName(one);
  const running = one.cropping || upload !== null;
  const Sign = { photo: FileText, video: Film, sound: Music, file: FileText }[
    wordOf(one)
  ];
  return (
    <li>
      <button
        type="button"
        className={covered ? "thumb covered" : "thumb"}
        aria-label={`Edit ${name}`}
        aria-haspopup="dialog"
        aria-describedby={id}
        onClick={open}
      >
        <Shown
          one={one}
          otherwise={
            <span className="thumb-sign">
              <Sign />
              <bdi>{name}</bdi>
            </span>
          }
        />
      </button>
      <span id={id} className={running ? "thumb-state" : "thumb-alt"}>
        {problem ? (
          <>
            <CircleAlert />
            <span className="visually-hidden">Failed</span>
          </>
        ) : running ? (
          <Progress one={one} name={name} />
        ) : description.trim() ? (
          <>
            ALT <Check />
            <span className="visually-hidden">is written</span>
          </>
        ) : (
          "+ ALT"
        )}
      </span>
      <button
        type="button"
        className="thumb-remove"
        aria-label={`${upload && !problem && !one.file ? "Cancel" : "Remove"} ${name}`}
        title={
          one.file === null
            ? undefined
            : keeps
              ? "It stays in the drive of the account."
              : "The server deletes it after about a day."
        }
        onClick={remove}
      >
        <X />
      </button>
    </li>
  );
}

function Progress({ one, name }: { one: Attachment; name: string }) {
  const part = one.upload?.part ?? null;
  return (
    <>
      <span>
        {one.upload === null
          ? "Cropping"
          : part === null
            ? "Waits for the files before it"
            : part < 1
              ? `${Math.floor(part * 100)}%`
              : "The server is processing it"}
      </span>
      <progress
        aria-label={`Upload of ${name}`}
        {...(part !== null && { value: part })}
      />
    </>
  );
}
