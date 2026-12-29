import { useCallback, useState } from "react";

import { useAccounts } from "../accounts";
import { Link } from "../Link";
import { useAccountPages } from "./account";
import { usePhoto } from "./photos";
import { webUrl } from "./url";
import "./mention.css";

/** Further mentions of a text are plain links. Each photo is a request. */
export const maxPills = 50;

interface Props {
  username: string;
  /** Empty for a user of the account's server. */
  host: string;
  /** Of the user, where the server tells it. */
  id?: string | undefined;
}

/** A mention of a user with their photo, which leads to their profile. */
export function Mention({ username, host, id }: Props) {
  const pages = useAccountPages();
  const { current } = useAccounts();
  const user = pages.nameOf(username, host);
  const own = pages.host;
  const asked = usePhoto(id);
  const url = current?.can.photosByName
    ? `https://${own}/avatar/@${encodeURIComponent(username)}@${user.host || own}`
    : asked;
  const isSelf =
    current?.address.toLowerCase() === `${username}@${own}`.toLowerCase() &&
    user.host === "";
  return (
    <Link
      className={isSelf ? "mention self" : "mention"}
      href={pages.user(username, host)}
    >
      <span className="mention-start">
        <Photo key={url} url={url} />@
      </span>
      {username}
      {user.host && <span className="mention-host">@{user.host}</span>}
    </Link>
  );
}

/** Takes the same room with and without a picture. */
function Photo({ url }: { url: string }) {
  const [failed, setFailed] = useState(false);
  // An image in the document may have failed before React listened.
  const check = useCallback((image: HTMLImageElement | null) => {
    if (image?.complete && image.naturalWidth === 0) {
      image.decode?.().catch(() => setFailed(true));
    }
  }, []);
  const src = failed ? undefined : webUrl(url)?.href;
  if (src === undefined) return <span className="mention-photo" />;
  return (
    <img
      ref={check}
      className="mention-photo"
      src={src}
      alt=""
      width="20"
      height="20"
      loading="lazy"
      decoding="async"
      referrerPolicy="no-referrer"
      onError={() => setFailed(true)}
    />
  );
}
