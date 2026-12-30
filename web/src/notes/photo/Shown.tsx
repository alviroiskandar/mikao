import {
  type ReactNode,
  useCallback,
  useLayoutEffect,
  useRef,
  useState,
} from "react";

import { kindOf } from "../files";
import { webUrl } from "../url";
import type { Attachment } from "../useAttachments";
import type { Picture } from "./picture";

interface Props {
  one: Pick<Attachment, "file" | "photo">;
  /** Shows in its place if nobody can show it. */
  otherwise: ReactNode;
}

/**
 * A photo that is attached: as the browser has it, or, after the page was loaded
 * again, as its server does.
 */
export function Shown({ one: { file, photo }, otherwise }: Props) {
  const [failed, setFailed] = useState<readonly string[]>([]);
  const fail = useCallback(
    (url: string) => setFailed((last) => [...last, url]),
    [],
  );
  if (photo?.picture) return <Drawn picture={photo.picture} />;
  const { type = "", url = "", thumbnailUrl = "" } = file ?? {};
  const isImage = kindOf({ type, thumbnailUrl }) === "image";
  const src = [thumbnailUrl, url]
    .map((one) => webUrl(one)?.href)
    .find((one) => one !== undefined && !failed.includes(one));
  if (!isImage || src === undefined) return otherwise;
  return <img key={src} src={src} alt="" onError={() => fail(src)} />;
}

export function Drawn({ picture: { small } }: { picture: Picture }) {
  const canvas = useRef<HTMLCanvasElement>(null);
  useLayoutEffect(() => {
    const { current } = canvas;
    if (current === null) return;
    current.width = small.width;
    current.height = small.height;
    current.getContext("2d")?.drawImage(small, 0, 0);
  }, [small]);
  return <canvas ref={canvas} />;
}
