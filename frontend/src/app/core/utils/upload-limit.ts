/**
 * The gateway's cap on one uploaded file (maxUploadBytes in
 * core/handlers/materialfiles.go, also used for course images). nginx and the
 * Ingress allow 12 MB of request so the multipart wrapper fits around it.
 *
 * Checked before sending: otherwise a phone uploaded the whole oversized file
 * first, and above 12 MB nginx answered 413 with an HTML page, which left the
 * screen with only a generic "upload failed".
 */
export const MAX_UPLOAD_BYTES = 10 * 1024 * 1024;

/** Files over the cap, as `"name" (12,3 MB)`; empty when all fit. */
export function oversizeFiles(files: File[]): string[] {
  return files
    .filter(f => f.size > MAX_UPLOAD_BYTES)
    .map(f => `"${f.name}" (${(f.size / (1024 * 1024)).toLocaleString('id-ID', { maximumFractionDigits: 1 })} MB)`);
}

/** The message for files that were left out for being too large. */
export function oversizeMessage(names: string[]): string {
  return `Berkas melebihi batas 10 MB: ${names.join(', ')}. Kecilkan atau pecah berkasnya, lalu pilih lagi.`;
}

/** A failed upload's message. A 413 comes from nginx as HTML with no JSON
 *  error, so it is named here; otherwise the gateway's own message wins. */
export function uploadErrorText(e: any, fallback: string): string {
  if (e?.status === 413) return 'Berkas melebihi batas 10 MB. Kecilkan atau pecah berkasnya, lalu coba lagi.';
  return e?.error?.error || fallback;
}
