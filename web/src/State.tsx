import { Ban, CircleCheck } from "lucide-react";
import type { ReactNode } from "react";

interface Props {
  good: boolean;
  children: ReactNode;
}

/** Says how something is, with a sign that tells good from bad. */
export function State({ good, children }: Props) {
  return (
    <span className={`state ${good ? "good" : "problem"}`}>
      {good ? <CircleCheck /> : <Ban />}
      <span>{children}</span>
    </span>
  );
}
