// What the browser tests read on their pages' windows: the fixtures' host window (test/fixtures/app.ts), and what an
// MCP App the tests write keeps there for them to read back.
import type { FixtureApp } from './fixtures/app.js';

/** A JSON-RPC message, as an MCP App and its host post them to each other. */
export type RpcMessage = {
  jsonrpc?: string;
  id?: string | number;
  method?: string;
  params?: Record<string, unknown>;
  result?: Record<string, unknown>;
  error?: { code: number; message: string };
};

declare global {
  interface Window {
    app: FixtureApp;
    /** An MCP App's: what the window posted it, in order. */
    said: RpcMessage[];
    /** An MCP App's: asks its host to initialize, and gives the host's answer. */
    init(protocolVersion?: string): Promise<RpcMessage>;
    /** An MCP App's: asks its host something, and gives the host's answer. */
    call(method: string, params?: Record<string, unknown>): Promise<RpcMessage>;
    /** An MCP App's: tells its host something (a notification). */
    tell(method: string, params?: Record<string, unknown>): void;
  }
}
