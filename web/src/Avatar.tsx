import { webUrl } from "./notes/url";

/**
 * The picture of an account. It comes from the account's server or yet
 * another one, which gets no referrer.
 */
export function Avatar({ url }: { url: string }) {
  const image = webUrl(url);
  if (image === null) return <span className="account-avatar" />;
  return (
    <img
      className="account-avatar"
      src={image.href}
      alt=""
      width="32"
      height="32"
      loading="lazy"
      decoding="async"
      referrerPolicy="no-referrer"
    />
  );
}
