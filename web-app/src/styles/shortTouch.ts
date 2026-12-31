// A phone on its side: too short for desktop or tablet chrome. The width bound keeps out a tablet whose viewport is
// short only because its keyboard is open (1366x470): phones reach 956px, and about 1060px when the browser is zoomed out.
export const SHORT_LANDSCAPE = "(pointer: coarse) and (max-height: 500px) and (max-width: 1100px)";
