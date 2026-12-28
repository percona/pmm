// Rows keyed by the header row. A quoted field may hold commas, doubled quotes and line breaks (RFC 4180).
export const parseCsv = (text: string): Record<string, string>[] => {
  const records: string[][] = [];
  let record: string[] = [];
  let field = '';
  let quoted = false;
  let started = false;

  for (let index = 0; index < text.length; index++) {
    const char = text[index];

    if (!quoted && (char === '\n' || (char === '\r' && text[index + 1] === '\n'))) {
      if (char === '\r') index++;

      records.push([...record, field]);
      record = [];
      field = '';
      started = false;
    } else {
      started = true;

      if (quoted && char === '"' && text[index + 1] === '"') {
        field += char;
        index++;
      } else if (char === '"') {
        quoted = !quoted;
      } else if (!quoted && char === ',') {
        record.push(field);
        field = '';
      } else {
        field += char;
      }
    }
  }

  if (started) records.push([...record, field]);

  const [header = [], ...rows] = records;
  const columns = header.map((column) => column.replace(/^\uFEFF/, ''));

  return rows.map((cells) => Object.fromEntries(columns.map((column, index) => [column, cells[index]])));
};
