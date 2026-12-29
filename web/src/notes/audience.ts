import { Globe, House, Lock, type LucideIcon, Mail } from "lucide-react";

import type { Visibility } from "../pagedata.gen";

/** The signs for who can see a note. */
export const audienceIcons: Record<Visibility, LucideIcon> = {
  public: Globe,
  home: House,
  followers: Lock,
  specified: Mail,
};
