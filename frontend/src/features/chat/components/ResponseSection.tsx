import { type ComponentProps } from 'react'
import ReactMarkdown from 'react-markdown'
import remarkGfm from 'remark-gfm'

interface ResponseSectionProps {
  title: string | null
  content: string
}

const markdownComponents = {
  a: ({ href, children }: ComponentProps<'a'>) => (
    <a href={href} target="_blank" rel="noopener noreferrer">
      {children}
    </a>
  ),
}

export function ResponseSection({ title, content }: ResponseSectionProps) {
  return (
    <section className="assistant-section-card">
      {title && <h2 className="assistant-section-title">{title}</h2>}
      <div className="assistant-markdown">
        <ReactMarkdown remarkPlugins={[remarkGfm]} components={markdownComponents}>
          {content}
        </ReactMarkdown>
      </div>
    </section>
  )
}
