/** Browser-local calendar dates used for the earnings period defaults. */
export function localDateString(date: Date): string {
  const year = date.getFullYear();
  const month = String(date.getMonth() + 1).padStart(2, '0');
  const day = String(date.getDate()).padStart(2, '0');
  return `${year}-${month}-${day}`;
}

export function monthStart(date: Date): string {
  const first = new Date(date.getFullYear(), date.getMonth(), 1);
  return localDateString(first);
}

export function today(date: Date): string {
  return localDateString(date);
}
