import { CloudAlert } from "lucide-react";

export function ServerError() {
  return (
    <div className="nothing">
      <CloudAlert />
      <h1>Something went wrong</h1>
      <p>mikao could not load this page. Please try again in a moment.</p>
    </div>
  );
}
