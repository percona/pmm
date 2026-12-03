import {
  getChangedLines,
  getTemplateNameLine,
  getYamlSyntaxError,
} from './TemplateEditorDialog.utils';

describe('TemplateEditorDialog utils', () => {
  it('finds a YAML syntax error with its line and column', () => {
    const error = getYamlSyntaxError('templates:\n  - name: [broken\n');
    expect(error).toEqual({
      line: expect.any(Number),
      column: expect.any(Number),
      message: expect.any(String),
    });
    expect(error?.line).toBeGreaterThanOrEqual(2);
    expect(error?.message).not.toContain('\n');
  });

  it('accepts YAML that parses', () => {
    expect(getYamlSyntaxError('templates:\n  - name: ok\n')).toBeUndefined();
  });

  it('finds the line of the first template name', () => {
    expect(getTemplateNameLine('templates:\n  - name: ok\n')).toBe(2);
    expect(getTemplateNameLine('templates: []')).toBeUndefined();
  });

  it('lists lines that are new or changed against a baseline', () => {
    const baseline = ['a', 'b', 'c', 'd'].join('\n');
    expect(getChangedLines(baseline, baseline)).toEqual([]);
    expect(getChangedLines(baseline, ['a', 'B', 'c', 'd'].join('\n'))).toEqual([
      2,
    ]);
    expect(
      getChangedLines(baseline, ['a', 'b', 'x', 'c', 'd'].join('\n'))
    ).toEqual([3]);
    expect(getChangedLines(baseline, ['a', 'c', 'd'].join('\n'))).toEqual([]);
  });
});
