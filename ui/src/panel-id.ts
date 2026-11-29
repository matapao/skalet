// The id a panel's components go by in a surface (its card, and every part of it as `${pid}__…`), from the panel's own
// id: shared by the compiler and the window, so nothing else here.

/** The id a panel's card goes by in its surface. */
export const pidFor = (id: string) => `p_${id.replace(/[^a-zA-Z0-9]+/g, '_')}`;
