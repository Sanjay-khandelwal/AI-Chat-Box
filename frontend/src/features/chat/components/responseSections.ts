export interface ResponseSectionData {
  id: string
  title: string | null
  content: string
}

export function splitResponseSections(markdown: string): ResponseSectionData[] {
  const sections: ResponseSectionData[] = []
  let title: string | null = null
  let lines: string[] = []
  let codeFence: { character: string; length: number } | null = null

  const addSection = () => {
    const content = lines.join('\n').trim()
    if (title !== null || content !== '') {
      sections.push({
        id: `section-${sections.length}`,
        title,
        content,
      })
    }
    lines = []
  }

  for (const line of markdown.split(/\r?\n/)) {
    const fence = line.match(/^ {0,3}(`{3,}|~{3,})/)
    if (fence) {
      const marker = fence[1]
      if (!codeFence) {
        codeFence = { character: marker[0], length: marker.length }
      } else if (marker[0] === codeFence.character && marker.length >= codeFence.length) {
        codeFence = null
      }
      lines.push(line)
      continue
    }

    const heading = codeFence ? null : line.match(/^ {0,3}#{1,3}[ \t]+(.+?)\s*#*\s*$/)
    if (heading) {
      addSection()
      title = heading[1].trim()
      continue
    }
    lines.push(line)
  }

  addSection()
  return sections
}
