import { Link } from "../Link";

export function NotFound() {
  return (
    <>
      <h1>Page not found</h1>
      <p>There is no page at this address.</p>
      <p>
        <Link href="/">Go to the front page</Link>
      </p>
    </>
  );
}
