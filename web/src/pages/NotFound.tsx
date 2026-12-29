import { ArrowLeft, Compass } from "lucide-react";

import { Link } from "../Link";

export function NotFound() {
  return (
    <div className="nothing">
      <Compass />
      <h1>Page not found</h1>
      <p>There is no page at this address.</p>
      <Link className="button" href="/">
        <ArrowLeft />
        Go to the front page
      </Link>
    </div>
  );
}
