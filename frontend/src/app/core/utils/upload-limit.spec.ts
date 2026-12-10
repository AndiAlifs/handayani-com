import { MAX_UPLOAD_BYTES, oversizeFiles, oversizeMessage, uploadErrorText } from './upload-limit';

describe('upload-limit', () => {
  const file = (name: string, size: number) => ({ name, size } as File);

  it('matches the gateway cap of 10 MB', () => {
    expect(MAX_UPLOAD_BYTES).toBe(10 * 1024 * 1024);
  });

  it('lists only files over the cap, with their size', () => {
    expect(oversizeFiles([file('a.pdf', MAX_UPLOAD_BYTES), file('b.pdf', 12.34 * 1024 * 1024)]))
      .toEqual(['"b.pdf" (12,3 MB)']);
    expect(oversizeFiles([])).toEqual([]);
  });

  it('names the limit in its message', () => {
    expect(oversizeMessage(['"b.pdf" (12,3 MB)'])).toContain('batas 10 MB: "b.pdf" (12,3 MB)');
  });

  it('turns nginx 413 into a size message, otherwise prefers the gateway error', () => {
    expect(uploadErrorText({ status: 413, error: '<html>' }, 'x')).toContain('10 MB');
    expect(uploadErrorText({ status: 400, error: { error: 'Tipe berkas tidak didukung' } }, 'x'))
      .toBe('Tipe berkas tidak didukung');
    expect(uploadErrorText({ status: 500 }, 'fallback')).toBe('fallback');
  });
});
