// @ts-check
// A small service on Skalet: it listens where Skalet says (SKALET_LISTEN_<NAME>), answers only what came through
// Skalet's front (x-skalet-proxy), keeps its data in SKALET_APP_DATA, and ends when Skalet closes its stdin.
import { createServer } from 'node:http';
import { readFileSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';

const env = process.env;
const token = env.SKALET_PROXY_TOKEN ?? '';
const counter = join(env.SKALET_APP_DATA ?? '.', 'count.json');

/** @returns {number} */
function count() {
  try {
    return Number(JSON.parse(readFileSync(counter, 'utf8')).count) || 0;
  } catch {
    return 0;
  }
}

/** What this service got from Skalet, without its secrets, for the owner to see. */
function given() {
  return Object.fromEntries(
    Object.entries(env).filter(([name]) => name.startsWith('SKALET_') && name !== 'SKALET_PROXY_TOKEN'),
  );
}

/**
 * @param {string} who
 * @returns {import('node:http').RequestListener}
 */
function handler(who) {
  return (request, response) => {
    if (request.url === '/health') {
      response.end('ok');
      return;
    }
    if (request.headers['x-skalet-proxy'] !== token) {
      response.statusCode = 403;
      response.end('Through Skalet only.');
      return;
    }
    if (request.url === '/env' && who === 'owner') {
      response.setHeader('content-type', 'application/json');
      response.end(
        JSON.stringify({
          skalet: given(),
          others: Object.keys(env)
            .filter((name) => !name.startsWith('SKALET_'))
            .sort(),
        }),
      );
      return;
    }
    if (request.url === '/count' && request.method === 'POST') {
      writeFileSync(counter, JSON.stringify({ count: count() + 1 }));
    }
    response.setHeader('content-type', 'text/html; charset=utf-8');
    response.end(`<!doctype html><title>Service hello</title><h1>Hello, ${who}</h1><p>Counted ${count()}.</p>`);
  };
}

/**
 * @param {string | undefined} address
 * @param {string} who
 */
function listen(address, who) {
  if (!address) throw new Error('Skalet gives this service SKALET_LISTEN_' + who.toUpperCase());
  const at = address.lastIndexOf(':');
  createServer(handler(who === 'main' ? 'owner' : 'guest')).listen(Number(address.slice(at + 1)), address.slice(0, at));
}

listen(env.SKALET_LISTEN_MAIN, 'main');
listen(env.SKALET_LISTEN_GUESTS, 'guests');
if (env.SKALET_EXIT_WITH_STDIN === '1') {
  process.stdin.on('data', () => {});
  process.stdin.on('end', () => process.exit(0));
}
