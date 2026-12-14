import messages from '../../../i18n/desktop.zh-CN.json' with { type: 'json' };

export const labels = messages;
export function format(template: string, values: Readonly<Record<string, string | number>>): string {
  return template.replace(/\{(\w+)\}/g, (_, name: string) => {
    const value = values[name];
    if (value === undefined) throw new Error(`i18n: missing value for {${name}}`);
    return String(value);
  });
}
