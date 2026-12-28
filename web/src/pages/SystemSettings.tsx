import { useState } from "react";

import { Administration } from "../Administration";
import { ApiError, send } from "../api";
import { Form } from "../Form";
import { useNavigate } from "../Link";
import type {
  SystemSettings as Data,
  Setting,
  SettingKind,
} from "../pagedata.gen";

export function SystemSettings({ data }: { data: Data }) {
  return (
    <Administration section="/admin/settings">
      <h1>System settings</h1>
      <p>A change applies at once, for all users.</p>
      {data.settings.map((setting) => (
        <SettingForm key={setting.name} setting={setting} />
      ))}
    </Administration>
  );
}

function SettingForm({ setting }: { setting: Setting }) {
  const { reload } = useNavigate();
  // What the input began with. The setting may since have been changed
  // elsewhere, which shows when the page's data is loaded again.
  const [start, setStart] = useState({ setting, saves: 0 });
  const [state, setState] = useState<"editing" | "loading" | "saved">(
    "editing",
  );
  if (state === "loading" && setting !== start.setting) {
    setStart({ setting, saves: start.saves + 1 });
    setState("saved");
  }
  const { fromForm, toText, Input } = kinds[setting.kind];
  const changed = state !== "loading" && setting.value !== start.setting.value;

  return (
    <section>
      <h2>{setting.title}</h2>
      <Form
        label="Save"
        submit={async (values) => {
          setState("editing");
          try {
            await send("PUT", `/admin/settings/${setting.name}`, {
              value: fromForm(values),
              // Shown below the input if it is not what that began with.
              seen: setting.value,
            });
          } catch (error) {
            if (error instanceof ApiError && error.code === "setting_changed") {
              reload();
            }
            throw error;
          }
          setState("loading");
          reload();
        }}
      >
        {/* The key replaces what was typed by the value as mikao stores it. */}
        <Input key={start.saves} setting={start.setting} />
        {changed && (
          <p className="problem" role="alert">
            Somebody has changed this to: {toText(setting.value)}. Saving
            replaces it.
          </p>
        )}
      </Form>
      <p role="status">{state === "saved" && "Saved."}</p>
    </section>
  );
}

interface Kind {
  fromForm: (values: FormData) => string;
  toText: (value: string) => string;
  Input: (props: { setting: Setting }) => React.ReactNode;
}

const ANY = "any";

/** How to show and change each kind; internal/service/settings.go. */
const kinds: Record<SettingKind, Kind> = {
  switch: {
    fromForm: (values) => String(values.has("value")),
    toText: (value) => (value === "true" ? "on" : "off"),
    Input: ({ setting }) => (
      <label className="switch">
        <input
          type="checkbox"
          name="value"
          defaultChecked={setting.value === "true"}
          autoComplete="off"
        />
        <span>{setting.description}</span>
      </label>
    ),
  },
  number: {
    fromForm: (values) => String(values.get("value")),
    toText: (value) => value,
    Input: ({ setting }) => (
      <label className="field">
        <span>{setting.description}</span>
        <input
          type="number"
          name="value"
          min={1}
          required
          defaultValue={setting.value}
          autoComplete="off"
        />
      </label>
    ),
  },
  servers: {
    fromForm: (values) => String(values.get("value")).trim() || ANY,
    toText: (value) =>
      value === ANY ? "any server" : value.replaceAll(" ", ", "),
    Input: ({ setting }) => (
      <label className="field">
        <span>{setting.description}</span>
        <textarea
          name="value"
          rows={4}
          defaultValue={
            setting.value === ANY ? "" : setting.value.replaceAll(" ", "\n")
          }
          autoComplete="off"
          autoCapitalize="none"
          spellCheck={false}
        />
        <small>
          One host name or URL per line. If there is none, any server is
          allowed.
        </small>
      </label>
    ),
  },
};
