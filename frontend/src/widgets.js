export function formatTime(value) {
  return value ? new Date(value).toLocaleString() : "Never";
}
export function exportBlob(blob, name) {
  const url = URL.createObjectURL(blob),
    a = document.createElement("a");
  a.href = url;
  a.download = name;
  a.click();
  setTimeout(() => URL.revokeObjectURL(url), 30000);
}
