// What the engine writes to Skalet's log: one line per message. A control character in an error's words or an address
// (a line break among them) would start a line of its own, as if the engine had written it.

/** The text on one line: each control character a space. */
// oxlint-disable-next-line no-control-regex -- the control characters are what is replaced
export const oneLine = (text: string) => text.replace(/[\u0000-\u001f\u007f]/g, ' ');
