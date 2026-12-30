import { Crop, Undo2 } from "lucide-react";
import { useEffect, useRef, useState } from "react";

import { fileName, wordOf } from "../files";
import { Overlay } from "../Overlay";
import type { Attachment, Attachments } from "../useAttachments";
import { CropView } from "./CropView";
import { Shown } from "./Shown";

interface Props {
  one: Attachment;
  attachments: Attachments;
  descriptionLimit: number;
  marksEach: boolean;
  keeps: boolean;
  close: () => void;
}

const titles = { photo: "Photo", video: "Video", sound: "Sound", file: "File" };

/**
 * What can be said about an attached file, and done with a photo. Everything is
 * in the draft at once, so there is nothing to lose however it closes.
 */
export function FileDialog(props: Props) {
  const { one, attachments, descriptionLimit, marksEach, keeps } = props;
  const { key, photo, cropping, problem } = one;
  const [framing, setFraming] = useState(false);
  const cropButton = useRef<HTMLButtonElement>(null);
  const wasFraming = useRef(false);
  useEffect(() => {
    if (wasFraming.current && !framing) cropButton.current?.focus();
    wasFraming.current = framing;
  }, [framing]);
  const word = wordOf(one);
  const whole = photo?.whole ?? photo;
  const picture = whole?.picture;
  if (framing && picture) {
    return (
      <Overlay
        title="Crop the photo"
        closed={props.close}
        mayClose={() => {
          setFraming(false);
          return false;
        }}
      >
        <CropView
          picture={picture}
          first={photo?.cut ?? null}
          keeps={keeps}
          cancel={() => setFraming(false)}
          crop={(cut) => {
            setFraming(false);
            void attachments.crop(key, cut);
          }}
        />
      </Overlay>
    );
  }
  return (
    <Overlay title={titles[word]} closed={props.close}>
      <div className="overlay-body file-dialog">
        <div className="photo-large">
          <Shown one={one} otherwise={<bdi>{fileName(one)}</bdi>} />
        </div>
        {word === "photo" && (
          <Cropping
            {...props}
            button={cropButton}
            frame={() => setFraming(true)}
          />
        )}
        {cropping && problem && <p className="problem">{problem}</p>}
        <label className="field">
          <span>
            {word === "photo"
              ? "Alt text, for those who cannot see the photo"
              : "Description, for those who cannot see or hear it"}
          </span>
          <textarea
            rows={3}
            value={one.description}
            maxLength={descriptionLimit || undefined}
            onChange={(event) =>
              attachments.say(key, { description: event.target.value })
            }
          />
        </label>
        {marksEach && (
          <label className="switch">
            <input
              type="checkbox"
              checked={one.sensitive}
              onKeyDown={(event) => {
                // It would send the note.
                if (event.key === "Enter") event.preventDefault();
              }}
              onChange={(event) =>
                attachments.say(key, { sensitive: event.target.checked })
              }
            />
            Sensitive: hide it until somebody clicks
          </label>
        )}
        <div className="actions">
          <button type="button" className="main-button" onClick={props.close}>
            Done
          </button>
        </div>
      </div>
    </Overlay>
  );
}

interface CroppingProps extends Props {
  button: React.RefObject<HTMLButtonElement | null>;
  frame: () => void;
}

/** Offers to crop a photo, or says why that is not possible. */
function Cropping({ one, attachments, button, frame }: CroppingProps) {
  const { key, file, photo, cropping, problem } = one;
  if (photo === undefined) {
    return (
      <p className="muted">
        To crop it, attach the photo again: the browser no longer has it.
      </p>
    );
  }
  if (!(photo.whole ?? photo).picture?.still) return null;
  const running = cropping && problem === "";
  return (
    <div>
      <div className="actions">
        <button
          ref={button}
          type="button"
          disabled={file === null || running}
          onClick={frame}
        >
          <Crop />
          Crop
        </button>
        {photo.whole && !cropping && (
          <button type="button" onClick={() => attachments.undo(key)}>
            <Undo2 />
            Undo the crop
          </button>
        )}
        {cropping && (
          <button type="button" onClick={() => attachments.keepAsItIs(key)}>
            Keep it as it is
          </button>
        )}
      </div>
      {file === null && !problem && (
        <p className="muted">You can crop it once it is uploaded.</p>
      )}
      {running && (
        <p className="muted" role="status">
          The cropped photo is on its way.
        </p>
      )}
      {photo.smaller && (
        <p className="muted">
          It has fewer pixels than before, as this browser cannot write more.
        </p>
      )}
    </div>
  );
}
