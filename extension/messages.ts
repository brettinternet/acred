// The messages between the extension's pages and the worker, and those of the
// native host, which internal/extension/protocol.go describes. Arguments of a
// fill and of a save hold secrets.

export interface WireError {
  code: string;
  message: string;
  details?: Record<string, unknown>;
}

export type Answer<T> = { result: T; error?: undefined } | { result?: undefined; error: WireError };

export type Agents = "allow" | "confirm" | "deny";
export type Match = "host" | "website" | "website-agents";

// A save. With replaces it edits the account that was viewed: what is neither
// given nor named in keep is removed.
export interface Account {
  alias: string;
  origins: string[];
  username?: string;
  password?: string;
  totp?: string;
  fields: Record<string, string>; // further fields, by name
  secret_fields: Record<string, string>;
  agents: Agents;
  match: Record<string, Match>; // by site
  opens?: string; // the page to open, which the form had in the row of its site
  replaces?: { alias: string; saved_at: string };
  keep?: string[]; // username, password, totp, and further fields that stay
  anyway?: boolean; // save it although the website has the username already
  generate_password?: boolean; // of a new account: acred makes the password
  tab?: string; // which the worker adds where a fill is to follow
}

// An account as it was viewed, to change its password.
export interface Change {
  alias: string;
  saved_at: string;
  tab?: string; // which the worker adds
}

// One whose new password was saved and not filled.
export interface Refill extends Change {
  change: boolean;
}

// A new password that was saved before what failed.
export interface Unfilled {
  alias: string;
  saved_at: string;
  replaced_at?: string; // of the old password, after a change
}

// A page asks to show or copy one value over a port of this name, by which the
// worker knows of a page that closed.
export const REVEAL = "reveal";
export interface Reveal {
  op: "show" | "copy";
  alias: string;
  field: string;
  saved_at: string; // of the account that was viewed
  replaced_at?: string; // of a previous password, in place of the current one
}

// Makes a previous password of the account that was viewed its password again.
export interface Use {
  alias: string;
  saved_at: string;
  replaced_at: string;
}

// What the host tells of one account: no stored secret.
export interface Viewed {
  alias: string;
  origins: string[];
  saved_at: string;
  agents: Agents;
  match?: Record<string, Match>; // of each site that is not "website"
  // The value is the username, or a further field that is not secret.
  fields: { name: string; value?: string; secret?: boolean; command?: boolean }[];
  opens?: string; // the page that is opened to sign in, if a site names one host
  page?: string; // that page, where the form shows it in the row of its site
  previous?: string[]; // when each previous password was replaced, newest first
  may: Reveal["op"][]; // what can be done with a secret
  asks?: boolean; // the person is asked first
}

// What the host lists of an account.
export interface Listed {
  alias: string;
  username?: string;
  origins: string[];
  totp: boolean;
  site?: string; // the host it was saved for, if the page is another
}

// What an import did: how many logins of the file, and the first of what was
// not imported of it, with why.
export interface Imported {
  added: number;
  here: number;
  skipped: number;
  left?: { name: string; why: string }[];
  more?: number; // those that left does not name
  columns?: string; // the columns that are not read
}

export interface Running {
  op: "fill" | "save" | "remove" | "import" | "use" | "change" | "refill";
  alias: string;
}

// How the last fill, save, removal, show, or copy failed.
export interface Failure {
  alias: string;
  message: string;
  saved?: Unfilled;
  done?: true; // nothing failed, and the message is said all the same
}

// What runs or failed. The worker pushes it over a port of this name.
export const PROGRESS = "progress";
export interface Progress {
  running?: Running;
  failure?: Failure;
  imported?: Imported; // only as an import ends
}

export interface Status extends Progress {
  name: string;
  connected: boolean;
  error: string;
  missing: boolean; // no host is installed
}

// What the extension's pages ask of the worker.
export type Request =
  | { op: "state" }
  | { op: "seen" } // the failure was shown
  // window is the browser window whose active tab is meant, for a page that has a
  // window of its own.
  | { op: "list"; window?: number }
  | { op: "view"; alias: string }
  // page is the origin the account was listed for, which the tab must still be at.
  | { op: "fill"; alias: string; window?: number; page?: string }
  // url is the page of the account, which a new tab opens.
  | { op: "open"; alias: string; url: string; window?: number }
  // window and page are a fill's, which follows a save of a generated password.
  | { op: "save"; account: Account; window?: number; page?: string }
  | { op: "remove"; account: { alias: string } }
  // From the settings page alone. The file is in base64, and dropped once sent.
  | { op: "import"; file?: { data: string } }
  | { op: "outcome" } // how the last import ended, which is then forgotten
  | { op: "use"; account: Use }
  // replaced_at is when the password before it was replaced, as the account says.
  | { op: "change"; account: Change; replaced_at?: string; window?: number; page?: string }
  | { op: "refill"; account: Refill; window?: number; page?: string }
  | { op: "rename"; name: string };

// An account or token that cannot be read, which the list leaves out.
export interface Unread {
  name?: string;
  token?: boolean;
}

// An agent's latest refusal on the site, with the account to open, if any.
export interface Refused {
  reason: string;
  alias?: string;
  add?: "site" | "account"; // what opening adds
}

// An account that may not be filled on the page.
export interface Other {
  alias: string;
  origins: string[];
}

export interface Listing {
  accounts: Listed[]; // those that may be filled on the page
  others: Other[];
  omitted?: number; // other accounts that did not fit in the answer
  add?: boolean; // the page's origin could be saved as a site
  opens?: string; // the page to keep with an account added here
  page?: string; // the origin listed for, which the worker adds
  unreadable?: Unread[];
  refused?: Refused;
}
export interface Saved {
  alias: string;
  origins: string[];
  filled?: boolean; // a form that sets or changes a password was filled
}
export interface Removed {
  removed: string;
}

export interface Replies {
  state: Status;
  seen: Answer<null>;
  list: Answer<Listing>;
  view: Answer<Viewed>;
  fill: Answer<null>; // answered when it starts, as open is
  open: Answer<null>;
  save: Answer<Saved>;
  remove: Answer<Removed>;
  use: Answer<Saved>;
  change: Answer<Saved>;
  refill: Answer<Saved>;
  show: Answer<PersonResults["show"]>; // over a REVEAL port, as copy is
  copy: Answer<PersonResults["copy"]>;
  import: Answer<Imported>;
  outcome: Answer<{ last?: Answer<Imported> }>;
  rename: Status;
}

// What the host asks of the extension. A close that wants no answer has ID 0.
export type HostRequest = { id: number } & (
  | { op: "pages"; args: { origins?: string[]; tab?: string } }
  | { op: "frames"; args: { page: string; tab?: string } }
  | { op: "create"; args: { url: string } }
  | { op: "open"; args: { page: string; realm: string; frame?: string; tab?: string } }
  | { op: "call"; args: { realm: string; op: string; arg?: unknown; main?: boolean } }
  | { op: "close"; args: { realm: string } }
);

// The host's answer to what the extension asked.
export type HostAnswer = { id: number; op?: undefined; result?: unknown; error?: WireError };

export interface Hello {
  protocol: number;
  script: string; // the digest of the scripts
  name: string;
  product: string;
  release: string; // the extension's
  unpacked: boolean; // loaded from a directory, and not from a store
}

// What the extension asks of the host: the hello, and what a person asks.
export type ExtensionRequest =
  | { op: "hello"; args: Hello }
  | { op: "list"; args: { url: string; path?: string } } // "" where the tab shows no website
  | { op: "view"; args: { alias: string } }
  // opened says that the tab was opened for the fill, on the account's page.
  | { op: "fill"; args: { tab: string; alias: string; opened?: boolean } }
  | { op: "save"; args: Account }
  | { op: "remove"; args: { alias: string } }
  | { op: "use"; args: Use }
  | { op: "change"; args: Change }
  | { op: "refill"; args: Refill }
  | { op: Reveal["op"]; args: Omit<Reveal, "op"> }
  | { op: "import"; args: { data: string } };

// The host's results of what a person asks.
export interface PersonResults {
  list: Listing;
  view: Viewed;
  // ended is set for a sign-in, which acred follows through its pages.
  fill: {
    alias: string;
    filled?: string[]; // the fields, and never their values
    frame?: string; // that of another origin which got the password
    submitted: boolean;
    ended?: string;
    advice?: string; // how it ended, and what to do
    steps?: number;
    refusal?: WireError; // what refused a later page
    no_form?: string; // the host of an opened page that showed no sign-in form
  };
  save: Saved;
  remove: Removed;
  use: Saved;
  change: Saved;
  refill: Saved;
  show: { value: string; expires_at?: string }; // when a code ends
  copy: { copied: string }; // the field, and never its value
  import: Imported;
}
