// A tool's answer as MCP gives it (a CallToolResult) as what memoryResults().add takes: its text, its value (its
// structured content, or else its text when that is JSON), its pictures and whether the call failed. What a host does
// between the call and ui.result: ui.result(results.add(resultFromMcp(call, answer)).id).

/** A tool's answer as MCP gives it. */
export type McpAnswer = { content?: readonly unknown[]; structuredContent?: unknown; isError?: boolean };
/** A call's answer as a result to add (memoryResults().add). */
export type McpResult = {
  server: string;
  tool: string;
  input?: unknown;
  ref?: string;
  at?: string;
  text: string;
  value?: unknown;
  images: { data: Uint8Array; mime: string }[];
  error?: true;
};

const PICTURES = /^image\/(png|jpeg|gif|webp)$/; // drawn by the window as they are
const BASE64 = /^[A-Za-z0-9+/]+={0,2}$/;
const record = (v: unknown): Record<string, unknown> =>
  v && typeof v === 'object' && !Array.isArray(v) ? (v as Record<string, unknown>) : {};

/** A call (its server, tool and input, and the host's own reference and time for it where it has them) and the answer
 *  it got, as a result to add. Its pictures are those of a kind the window draws, at most `pictures` of them and
 *  `bytes` in all (8 and 8 MiB unless said); a picture that is not base64 is left out. */
export function resultFromMcp(
  call: { server: string; tool: string; input?: unknown; ref?: string; at?: string },
  answer: McpAnswer,
  o: { pictures?: number; bytes?: number } = {},
): McpResult {
  const content = (answer.content ?? []).map(record);
  const text = content
    .flatMap((item) => (item.type === 'text' && typeof item.text === 'string' ? [item.text] : []))
    .join('\n');
  let value = answer.structuredContent;
  if (value === undefined && text) {
    try {
      value = JSON.parse(text);
    } catch {
      /* a text, not JSON */
    }
  }
  const images: McpResult['images'] = [];
  let bytes = 0;
  for (const item of content) {
    if (
      item.type !== 'image' ||
      typeof item.data !== 'string' ||
      typeof item.mimeType !== 'string' ||
      !PICTURES.test(item.mimeType) ||
      !BASE64.test(item.data)
    )
      continue;
    const data = Buffer.from(item.data, 'base64');
    if (images.length >= (o.pictures ?? 8) || bytes + data.length > (o.bytes ?? 8 * 1024 * 1024)) break;
    bytes += data.length;
    images.push({ data, mime: item.mimeType });
  }
  return {
    ...call,
    text,
    ...(value === undefined ? {} : { value }),
    images,
    ...(answer.isError === true ? { error: true as const } : {}),
  };
}
