import { type Dispatch, type SetStateAction, useEffect, useRef } from "react";

import type { Account, NoteFile } from "../pagedata.gen";
import { type Draft, type DraftFile, keyOfFile } from "./draft";
import { CropError, cropped, type Picture, readPicture } from "./photo/picture";
import { type Cut, type Photo, usePhotos, type Whole } from "./photo/usePhotos";
import { type Said, type Upload, useUploads } from "./uploads";

/** A file of a draft, or one on its way to it. */
export interface Attachment {
  key: string;
  name: string;
  type: string;
  /** Null until it has arrived. */
  file: DraftFile["file"] | null;
  description: string;
  sensitive: boolean;
  /** Of the file, or of the cropped photo that takes its place. */
  upload: Upload | null;
  /** Undefined if the browser has not got it, or no more. */
  photo: Photo | undefined;
  /** It was cropped, but the whole one is still in the draft. */
  cropping: boolean;
  /** Why it did not arrive or was not cropped, or nothing. */
  problem: string;
}
export type Attachments = ReturnType<typeof useAttachments>;

/** What takes the place of a photo once it has arrived. */
interface Next {
  source: File;
  picture: Picture | null;
  whole: Whole | null;
  cut: Cut;
  smaller: boolean;
}

/** Whether the server has deleted a file that no note has got. */
const isDeleted = ({ keptUntil }: DraftFile["file"]) =>
  Boolean(keptUntil) && Date.parse(keptUntil ?? "") < Date.now();

/** Uploads the files of a draft, shows them and crops photos. */
export function useAttachments(
  account: Account,
  draft: Draft,
  setDraft: Dispatch<SetStateAction<Draft>>,
  limitOf: (file: File) => number,
  /** Is told of each file that the server has got. */
  keep: (stored: NoteFile, source: File) => void,
) {
  const photos = usePhotos();
  /** Of crops that were asked for: null until the part is cut out. */
  const nexts = useRef(new Map<string, { next: Next | null }>());

  const change = (key: string, changes: Partial<DraftFile>) =>
    setDraft((last) => ({
      ...last,
      files: last.files.map((one) =>
        keyOfFile(one) === key ? { ...one, ...changes } : one,
      ),
    }));

  const { uploads, add, say, remove, busy } = useUploads(
    account,
    limitOf,
    (file, { key, file: source, replaces }, said) => {
      if (!replaces) {
        keep(file, source);
        const { description, sensitive } = { ...file, ...said };
        setDraft((last) => ({
          ...last,
          files: [...last.files, { key, file, description, sensitive }],
        }));
        return;
      }
      // Never added: without the photo that it was cut out of, nobody wants it.
      const next = nexts.current.get(key)?.next;
      nexts.current.delete(key);
      if (!next) return;
      keep(file, source);
      change(key, { file, cropping: false, cropped: next.whole !== null });
      void photos.put(key, source, next);
    },
  );

  /** Forgets a crop that has not arrived. */
  function stop(key: string) {
    const picture = nexts.current.get(key)?.next?.picture;
    if (picture && picture !== photos.get(key)?.whole?.picture) {
      picture.small.close();
    }
    nexts.current.delete(key);
    remove(key);
  }

  function replace(key: string, next: Next) {
    nexts.current.set(key, { next });
    change(key, { cropping: true });
    add([{ key, file: next.source, replaces: true }]);
  }

  // Another draft has taken the place of the last one.
  // biome-ignore lint/correctness/useExhaustiveDependencies: only another draft counts
  useEffect(() => {
    const wanted = new Set([
      ...draft.files.map(keyOfFile),
      ...uploads.filter(({ replaces }) => !replaces).map(({ key }) => key),
    ]);
    for (const key of photos.keys()) {
      if (wanted.has(key)) continue;
      stop(key);
      photos.drop(key);
    }
  }, [draft.key]);

  const all: Attachment[] = [
    ...draft.files.map((one) => {
      const { file, description, sensitive, cropping = false } = one;
      const key = keyOfFile(one);
      const photo = photos.get(key);
      const upload = uploads.find((some) => some.key === key) ?? null;
      const problem =
        upload?.error ||
        photo?.problem ||
        (nexts.current.has(key)
          ? ""
          : "The page was left before the cropped photo had arrived.");
      return {
        ...{
          key,
          name: file.name,
          type: photo?.source.type || file.type || "",
        },
        ...{ file, description, sensitive, upload, photo, cropping },
        problem: cropping ? problem : "",
      };
    }),
    ...uploads
      .filter(({ replaces }) => !replaces)
      .map((upload) => ({
        ...{ key: upload.key, name: upload.name, type: upload.type },
        ...{ file: null, upload, photo: photos.get(upload.key) },
        description: upload.said.description ?? "",
        sensitive: upload.said.sensitive ?? false,
        ...{ cropping: false, problem: upload.error },
      })),
  ];

  return {
    all,
    /** Something is on its way, which stops when the composer goes. */
    busy: busy || nexts.current.size > 0,
    /** A photo is not what its author wants it to be. */
    unfinished: draft.files.some(({ cropping }) => cropping),
    add(files: File[]) {
      const sending = files.map((file) => ({
        ...{ key: crypto.randomUUID(), file, replaces: false },
      }));
      for (const { key, file } of sending) void photos.put(key, file);
      add(sending);
    },
    say(key: string, said: Said) {
      if (draft.files.some((one) => keyOfFile(one) === key)) change(key, said);
      else say(key, said);
    },
    remove(key: string) {
      stop(key);
      photos.drop(key);
      setDraft((last) => ({
        ...last,
        files: last.files.filter((one) => keyOfFile(one) !== key),
      }));
    },

    /** Takes a part of a photo, always of the whole one. */
    async crop(key: string, cut: Cut) {
      const file = draft.files.find((one) => keyOfFile(one) === key)?.file;
      const photo = photos.get(key);
      if (!file || !photo) return;
      const { source, picture } = photo;
      const whole = photo.whole ?? { file, source, picture };
      const still = whole.picture?.still;
      if (!still) return;
      stop(key);
      const mine = { next: null };
      nexts.current.set(key, mine);
      // From now on nothing can be posted with the whole photo.
      change(key, { cropping: true });
      photos.change(key, { cut, problem: "" });
      try {
        const made = await cropped(whole.source, still, cut.frame, cut.ratio);
        const small = await readPicture(made.file);
        const next = { source: made.file, picture: small, whole, cut };
        if (nexts.current.get(key) === mine) {
          replace(key, { ...next, smaller: made.smaller });
        } else small?.small.close();
      } catch (caught) {
        if (nexts.current.get(key) !== mine) return;
        nexts.current.delete(key);
        photos.change(key, {
          problem:
            caught instanceof CropError
              ? caught.message
              : "The browser could not crop it.",
        });
      }
    },
    /** Gives up a crop that has not arrived. */
    keepAsItIs(key: string) {
      stop(key);
      photos.change(key, { problem: "" });
      change(key, { cropping: false });
    },
    /** Takes the whole photo again, which is still in the drive. */
    undo(key: string) {
      const photo = photos.get(key);
      if (!photo?.whole || !photo.cut) return;
      const { file, source, picture } = photo.whole;
      stop(key);
      if (isDeleted(file)) {
        const next = { source, picture, whole: null, smaller: false };
        replace(key, { ...next, cut: photo.cut });
        return;
      }
      change(key, { file, cropped: false, cropping: false });
      photos.restore(key);
    },
  };
}
