// The pictograms of the page: markup written here, never taken from data.
// The four kinds use the same pictures and colours as the main app.

const svg = (body: string, size = 14) =>
  `<svg xmlns="http://www.w3.org/2000/svg" width="${size}" height="${size}" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${body}</svg>`;

export const PICTOGRAMS: Record<string, string> = {
  // a card with a column of labels and lines of values
  entries: svg('<rect x="1.5" y="3" width="13" height="10" rx="1.5"/><path d="M6 3v10M8.5 6.5h3.5M8.5 9.5h3.5"/>'),
  // a page with a folded corner
  documents: svg('<path d="M4 1.5h5.5L13 5v9.5H4zM9.5 1.5V5H13M6.5 8.5h4M6.5 11.5h4"/>'),
  // two things with an arrow from one up to the other
  links: svg('<circle cx="3" cy="13" r="1.7" fill="currentColor"/><circle cx="13" cy="3" r="1.7" fill="currentColor"/><path d="M5.4 10.6 10 6M7 5.8h3.2V9"/>'),
  // a speech bubble
  comments: svg('<path d="M3.5 2.5h9A1.5 1.5 0 0 1 14 4v5.5a1.5 1.5 0 0 1-1.5 1.5H8l-3 2.5V11H3.5A1.5 1.5 0 0 1 2 9.5V4a1.5 1.5 0 0 1 1.5-1.5z"/>'),
  // a picture: frame, sun and hill
  icons: svg('<rect x="2" y="2.5" width="12" height="11" rx="1.5"/><circle cx="5.6" cy="6" r="1.1"/><path d="M2.5 12l3.5-3.5 2.5 2.5 2-2 3 3"/>'),
  // an asterisk: the key must be given
  required: svg('<path d="M8 3v10M3.7 5.5l8.6 5M12.3 5.5l-8.6 5"/>', 11),
  // sliders: the folder has configuration of its own
  config: svg('<path d="M2 4.5h7M12 4.5h2M2 11.5h2M7 11.5h7"/><circle cx="10.5" cy="4.5" r="1.6"/><circle cx="5.5" cy="11.5" r="1.6"/>', 13),
};
