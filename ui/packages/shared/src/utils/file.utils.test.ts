/**
 * Copyright (C) 2026 Percona LLC
 *
 * This program is free software: you can redistribute it and/or modify
 * it under the terms of the GNU Affero General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * This program is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
 * GNU Affero General Public License for more details.
 *
 * You should have received a copy of the GNU Affero General Public License
 * along with this program. If not, see <https://www.gnu.org/licenses/>.
 */

import { downloadBlob, downloadTextFile, readFileAsText } from './file.utils';

const mockDownloadEnvironment = () => {
  const createObjectURL = jest.fn<string, [Blob | MediaSource]>(
    () => 'blob:mock-url'
  );
  const revokeObjectURL = jest.fn<void, [string]>();
  const originalCreateObjectURL = URL.createObjectURL;
  const originalRevokeObjectURL = URL.revokeObjectURL;

  URL.createObjectURL = createObjectURL;
  URL.revokeObjectURL = revokeObjectURL;

  const clickSpy = jest
    .spyOn(HTMLAnchorElement.prototype, 'click')
    .mockImplementation(() => {});

  return {
    createObjectURL,
    revokeObjectURL,
    clickSpy,
    restore: () => {
      jest.restoreAllMocks();
      URL.createObjectURL = originalCreateObjectURL;
      URL.revokeObjectURL = originalRevokeObjectURL;
    },
  };
};

describe('downloadBlob', () => {
  let env: ReturnType<typeof mockDownloadEnvironment>;

  beforeEach(() => {
    jest.useFakeTimers();
    env = mockDownloadEnvironment();
  });

  afterEach(() => {
    env.restore();
    jest.useRealTimers();
  });

  it('clicks a hidden anchor with the blob URL and suggested filename', () => {
    const blob = new Blob(['data']);

    downloadBlob(blob, 'report.pdf');

    expect(env.createObjectURL).toHaveBeenCalledWith(blob);
    expect(env.clickSpy).toHaveBeenCalledTimes(1);

    const anchor = env.clickSpy.mock.instances[0] as HTMLAnchorElement;
    expect(anchor.href).toContain('blob:mock-url');
    expect(anchor.download).toBe('report.pdf');
    // The anchor is hidden so it never affects layout or focus order.
    expect(anchor.style.display).toBe('none');
    // Anchor is removed after the click; nothing lingers in the DOM.
    expect(document.querySelector('a')).toBeNull();
  });

  it('defers revoking the object URL until after the current tick', () => {
    downloadBlob(new Blob(['data']), 'report.pdf');

    // Not revoked synchronously — Safari/Firefox race the download otherwise.
    expect(env.revokeObjectURL).not.toHaveBeenCalled();
    jest.runAllTimers();
    expect(env.revokeObjectURL).toHaveBeenCalledWith('blob:mock-url');
  });

  it('removes the anchor and still revokes the URL when the anchor click throws', () => {
    env.clickSpy.mockImplementation(() => {
      throw new Error('click failed');
    });

    expect(() => downloadBlob(new Blob(['data']), 'report.pdf')).toThrow(
      'click failed'
    );
    // The finally block cleans up even on the throw path.
    expect(document.querySelector('a')).toBeNull();
    jest.runAllTimers();
    expect(env.revokeObjectURL).toHaveBeenCalledWith('blob:mock-url');
  });
});

describe('downloadTextFile', () => {
  let env: ReturnType<typeof mockDownloadEnvironment>;

  beforeEach(() => {
    jest.useFakeTimers();
    env = mockDownloadEnvironment();
  });

  afterEach(() => {
    env.restore();
    jest.useRealTimers();
  });

  it('creates and clicks a download link with the given filename', () => {
    downloadTextFile(
      'my-template.yaml',
      'name: my-template\n',
      'application/x-yaml'
    );

    expect(env.createObjectURL).toHaveBeenCalledTimes(1);
    const [blob] = env.createObjectURL.mock.calls[0] as [Blob];
    expect(blob.type).toBe('application/x-yaml');

    expect(env.clickSpy).toHaveBeenCalledTimes(1);
    const anchor = env.clickSpy.mock.instances[0] as HTMLAnchorElement;
    expect(anchor.download).toBe('my-template.yaml');
    expect(anchor.href).toBe('blob:mock-url');

    expect(env.revokeObjectURL).not.toHaveBeenCalled();
    jest.runAllTimers();
    expect(env.revokeObjectURL).toHaveBeenCalledWith('blob:mock-url');
  });

  it('accepts a custom mime type', () => {
    downloadTextFile('a.txt', 'content', 'text/plain');

    const [blob] = env.createObjectURL.mock.calls[0] as [Blob];
    expect(blob.type).toBe('text/plain');
  });
});

describe('readFileAsText', () => {
  afterEach(() => {
    jest.restoreAllMocks();
  });

  it('resolves with the file text content when FileReader succeeds', async () => {
    const file = new File(['hello world'], 'greeting.txt', {
      type: 'text/plain',
    });

    await expect(readFileAsText(file)).resolves.toBe('hello world');
  });

  it('resolves with an empty string when the file is empty', async () => {
    const file = new File([''], 'empty.txt', { type: 'text/plain' });

    await expect(readFileAsText(file)).resolves.toBe('');
  });

  it('defaults to an empty string if reader.result is null', async () => {
    const file = new File(['data'], 'null-result.txt', { type: 'text/plain' });

    // Spy on readAsText to simulate an unexpected null result on load
    jest
      .spyOn(FileReader.prototype, 'readAsText')
      .mockImplementation(function (this: FileReader) {
        Object.defineProperty(this, 'result', { value: null });
        this.onload?.(new ProgressEvent('load') as ProgressEvent<FileReader>);
      });

    await expect(readFileAsText(file)).resolves.toBe('');
  });

  it('rejects with reader.error when FileReader fails', async () => {
    const file = new File(['corrupt'], 'corrupt.txt', { type: 'text/plain' });
    const mockError = new DOMException(
      'Failed to read file',
      'NotReadableError'
    );

    // Spy on readAsText to simulate a read error
    jest
      .spyOn(FileReader.prototype, 'readAsText')
      .mockImplementation(function (this: FileReader) {
        Object.defineProperty(this, 'error', { value: mockError });
        this.onerror?.(new ProgressEvent('error') as ProgressEvent<FileReader>);
      });

    await expect(readFileAsText(file)).rejects.toBe(mockError);
  });
});
