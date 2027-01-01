export function mountLab(
  element: HTMLElement,
  options: { text: string; kind?: string },
  send: (action: 'save' | 'excel' | 'open' | 'notebook', data: string) => void,
): { accept: (source: string) => void; report: (message: string) => void }
export function sheet(cells: Record<string,string>): Map<string,number>
export function excel(cells: Record<string,string>): string
