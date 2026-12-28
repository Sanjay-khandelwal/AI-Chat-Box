export function openDocument(file: File, location?: string): void {
  const objectURL = URL.createObjectURL(file)
  const page = location?.match(/\bpage\s+(\d+)\b/i)?.[1]
  const isPDF = file.type === 'application/pdf' || file.name.toLowerCase().endsWith('.pdf')
  const href = isPDF && page ? `${objectURL}#page=${page}` : objectURL
  const link = document.createElement('a')
  link.href = href
  link.target = '_blank'
  link.rel = 'noopener noreferrer'
  document.body.append(link)
  link.click()
  link.remove()
}
