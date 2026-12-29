import { accountApi, forgetAccounts } from "./accounts";
import { tell } from "./happened";
import { noteAnswer } from "./notes/memory";
import type { Account } from "./pagedata.gen";

/** Why a request to the JSON API failed; docs/api/README.md. */
export class ApiError extends Error {
  constructor(
    readonly code: string,
    message: string,
  ) {
    super(message);
  }
}

type Method = "GET" | "POST" | "PUT" | "DELETE";

/** The account that a page shows, whoever is logged in by now. */
type Shown = Pick<Account, "id" | "address">;

/**
 * Asks the JSON API for something, or to change it. Throws an ApiError,
 * whose message is meant for the reader. T is what the operation answers.
 */
export const send = <T = void>(
  method: Method,
  path: string,
  body?: object,
): Promise<T> => ask<T>(null, method, path, body);

/**
 * Tells which connection a request is meant for. If somebody else has logged in
 * since, who has connected the same account, the address leads to theirs. mikao
 * refuses the request then.
 */
const connectionOf = ({ id }: Shown) => ({ "Mikao-Connection": id });

/** Is send for an operation of an account; path is what follows it. */
export const sendAs = <T = void>(
  account: Shown,
  method: Method,
  path: string,
  body?: object,
): Promise<T> => ask<T>(account, method, path, body);

async function ask<T>(
  account: Shown | null,
  method: Method,
  path: string,
  body?: object,
): Promise<T> {
  const url = `/api/v1${account ? accountApi(account) : ""}${path}`;
  const headers = {
    ...(body && { "Content-Type": "application/json" }),
    ...(account && connectionOf(account)),
  };
  // Those who keep something are told of every change, however it ends.
  const tellThem = (what: "changing" | "changed") => {
    if (method !== "GET") tell({ what, accountId: account?.id ?? null, path });
  };
  tellThem("changing");
  const at = performance.now();
  try {
    let response: Response;
    try {
      response = await fetch(url, {
        method,
        ...(Object.keys(headers).length > 0 && { headers }),
        ...(body && { body: JSON.stringify(body) }),
      });
    } catch {
      throw new ApiError("unreachable", "mikao cannot be reached.");
    }
    if (response.status === 204) return undefined as T;
    const text = await response.text().catch(() => "");
    const answer = answerOf<T>(response.status, text);
    noteAnswer(answer, at);
    return answer;
  } finally {
    tellThem("changed");
  }
}

function answerOf<T>(status: number, text: string): T {
  let error: { code: string; message: string };
  try {
    const answer = JSON.parse(text);
    if (status >= 200 && status < 300) return answer;
    error = answer.error;
    if (typeof error.message !== "string") throw new Error("no message");
  } catch {
    // From a proxy, for example.
    throw new ApiError("unknown", `mikao answered ${status}.`);
  }
  // Others may use the browser from now on.
  if (error.code === "not_logged_in") forgetAccounts();
  throw new ApiError(error.code, error.message);
}

interface Upload {
  /** Is told how much was sent, from 0 to 1. */
  progress: (part: number) => void;
  /** Cancels it. The error is that of the signal then. */
  signal: AbortSignal;
}

/**
 * Sends a file as the body of a request of an account. fetch does not tell how far it has
 * got.
 */
export function sendFile<T>(
  account: Shown,
  path: string,
  file: File,
  { progress, signal }: Upload,
): Promise<T> {
  return new Promise((resolve, reject) => {
    const request = new XMLHttpRequest();
    const cancel = () => request.abort();
    request.open("POST", `/api/v1${accountApi(account)}${path}`);
    for (const [name, value] of Object.entries(connectionOf(account))) {
      request.setRequestHeader(name, value);
    }
    request.setRequestHeader("Content-Type", "application/octet-stream");
    request.setRequestHeader(
      "Content-Disposition",
      `attachment; filename*=UTF-8''${headerValue(file.name)}`,
    );
    request.upload.onprogress = ({ loaded, total }) =>
      progress(total > 0 ? loaded / total : 0);
    request.onload = () => {
      try {
        resolve(answerOf<T>(request.status, request.responseText));
      } catch (error) {
        reject(error);
      }
    };
    request.onerror = () =>
      reject(new ApiError("unreachable", "The upload broke off."));
    request.onabort = () => reject(signal.reason);
    request.onloadend = () => signal.removeEventListener("abort", cancel);
    signal.addEventListener("abort", cancel);
    if (signal.aborted) reject(signal.reason);
    else request.send(file);
  });
}

/** Percent-encodes also what RFC 5987 does not allow as it is. */
const headerValue = (text: string) =>
  encodeURIComponent(text.toWellFormed()).replace(
    /['()*]/g,
    (character) => `%${character.charCodeAt(0).toString(16)}`,
  );
