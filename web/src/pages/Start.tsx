import { Link } from "../Link";

export function Start() {
  return (
    <>
      <h1>Your accounts</h1>
      <p>You have no Misskey accounts here yet.</p>
      <p>
        <Link href="/settings/account">Go to your settings</Link>
      </p>
    </>
  );
}
