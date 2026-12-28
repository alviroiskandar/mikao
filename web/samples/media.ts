const svg = (width: number, height: number, content: string) =>
  `<svg xmlns="http://www.w3.org/2000/svg" width="${width}" height="${height}" viewBox="0 0 ${width} ${height}">${content}</svg>`;

/** The images of the samples by name. Every other file is missing. */
export const images: Record<string, string> = {
  "photo.svg": svg(
    1200,
    800,
    '<rect width="1200" height="800" fill="#8cf"/><circle cx="900" cy="200" r="90" fill="#fd4"/><path d="M0 800V500l300-150 400 250 300-120 200 100v220z" fill="#496"/>',
  ),
  "avatar.svg": svg(
    100,
    100,
    '<rect width="100" height="100" fill="#c9a"/><circle cx="50" cy="45" r="20" fill="#fff"/><path d="M10 100a40 32 0 0 1 80 0z" fill="#fff"/>',
  ),
  "cat.svg": svg(
    64,
    64,
    '<path d="M8 6l14 12h20L56 6v34a24 20 0 0 1-48 0z" fill="#e90"/><circle cx="23" cy="34" r="4"/><circle cx="41" cy="34" r="4"/>',
  ),
  "wide.svg": svg(
    240,
    64,
    '<rect width="240" height="64" rx="12" fill="#537"/><path d="M20 32h200" stroke="#fff" stroke-width="10"/>',
  ),
};
