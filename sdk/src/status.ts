// What an app says of itself as it runs, which the launcher shows as the dot on its box: its work in progress (busy:
// Working) and what waits for the person (needs: Needs you, a question or an approval). It goes over Skalet's local
// socket (SKALET_SPACES, which every app's service gets), as app.status after app.hello with the app's own token
// (internal/spaces/local.go, schemas/app-status.schema.json). One connection, opened at the first report and never
// holding the process; it opens again, quietly, while the app still reports something, since Skalet takes back what an
// app said when the connection that said it ends. Where no Skalet runs the app, reporting does nothing.
import { createConnection, type Socket } from 'node:net';
import type { SpacesSocket } from './app.ts';

/** What an app reports of itself: each a count, 0 or left out for none. */
export type AppStatus = { busy?: number; needs?: number };

/** The largest count Skalet takes (StatusMost in internal/spaces/limits.go): a number for a dot, never a queue. */
const MOST = 1000;
/** How long the reporter waits before it opens its connection again, after one ended while the app still reported
 *  something: soon enough that the dot comes back while Skalet restarts, rarely enough to cost nothing if it doesn't. */
const AGAIN_MS = 2000;
/** The protocol of Skalet's local socket (internal/spaces: Protocol). */
const PROTOCOL = 1;

/** Connects to a local socket's address: unix:<path>, or tcp:<host>:<port>. */
export type Connect = (address: string) => Socket;

const connectTo: Connect = (address) => {
  if (address.startsWith('unix:')) return createConnection({ path: address.slice('unix:'.length) });
  const rest = address.slice('tcp:'.length);
  const at = rest.lastIndexOf(':');
  return createConnection({ host: rest.slice(0, at), port: Number(rest.slice(at + 1)) });
};

/** A count as Skalet takes it: a whole number from 0 to MOST. */
const count = (value: number | undefined) =>
  Number.isFinite(value) ? Math.min(MOST, Math.max(0, Math.floor(value ?? 0))) : 0;

const line = (message: object) => JSON.stringify({ jsonrpc: '2.0', ...message }) + '\n';

/** Reports an app's status to the Skalet whose socket it has; with none (the app on its own), reporting does nothing. */
export class StatusReporter {
  readonly #socket: SpacesSocket | undefined;
  readonly #connect: Connect;
  readonly #againMs: number;
  #latest = { busy: 0, needs: 0 };
  #connection: Socket | undefined;
  #again: ReturnType<typeof setTimeout> | undefined;
  #closed = false;

  constructor(socket: SpacesSocket | undefined, options: { connect?: Connect; againMs?: number } = {}) {
    this.#socket = socket;
    this.#connect = options.connect ?? connectTo;
    this.#againMs = options.againMs ?? AGAIN_MS;
  }

  /** Says how the app is now; what it leaves out is 0. */
  report(status: AppStatus) {
    this.#latest = { busy: count(status.busy), needs: count(status.needs) };
    if (!this.#socket || this.#closed) return;
    if (this.#connection) this.#connection.write(line({ method: 'app.status', params: this.#latest }));
    else if (this.#again === undefined) this.#open(this.#socket);
  }

  /** Ends the connection, and reports no more. */
  close() {
    this.#closed = true;
    clearTimeout(this.#again);
    this.#again = undefined;
    this.#connection?.destroy();
    this.#connection = undefined;
  }

  #open(socket: SpacesSocket) {
    const connection = this.#connect(socket.address);
    this.#connection = connection;
    connection.unref();
    connection.setEncoding('utf8');
    connection.on('data', () => undefined); // Skalet's answers say nothing the app needs
    connection.on('error', () => undefined); // its end follows ('close'), which is what counts
    connection.on('close', () => {
      if (this.#connection !== connection) return;
      this.#connection = undefined;
      const left = this.#latest.busy > 0 || this.#latest.needs > 0;
      if (this.#closed || !left) return;
      this.#again = setTimeout(() => {
        this.#again = undefined;
        if (!this.#closed && !this.#connection) this.#open(socket);
      }, this.#againMs);
      this.#again.unref();
    });
    // The hello and the status in one go: Skalet reads its lines in order, and takes the status once the hello did.
    connection.write(
      line({ id: 1, method: 'app.hello', params: { token: socket.token, protocol: PROTOCOL } }) +
        line({ method: 'app.status', params: this.#latest }),
    );
  }
}
