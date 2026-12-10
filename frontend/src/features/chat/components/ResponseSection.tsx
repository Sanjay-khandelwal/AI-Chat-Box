import { type ComponentProps } from 'react'
import ReactMarkdown from 'react-markdown'
import remarkGfm from 'remark-gfm'

type MarkdownNode = {
  type: string
  value?: string
  children?: MarkdownNode[]
}

interface ResponseSectionProps {
  title: string | null
  content: string
}

function remarkLineBreaks() {
  return (tree: MarkdownNode) => {
    function replaceBreaks(node: MarkdownNode) {
      if (!node.children) {
        return
      }

      node.children = node.children.flatMap((child) => {
        if (child.type !== 'html' || !child.value || !/<br\s*\/?>/i.test(child.value)) {
          replaceBreaks(child)
          return [child]
        }

        return child.value.split(/(<br\s*\/?>)/gi).flatMap((part) => {
          if (!part) {
            return []
          }
          if (/^<br\s*\/?>$/i.test(part)) {
            return [{ type: 'break' }]
          }
          return [{ type: 'text', value: part }]
        })
      })
    }

    replaceBreaks(tree)
  }
}

const markdownComponents = {
  a: ({ href, children }: ComponentProps<'a'>) => (
    <a href={href} target="_blank" rel="noopener noreferrer">
      {children}
    </a>
  ),
  img: ({ src, alt }: ComponentProps<'img'>) => (
    <img className="generated-image" src={src} alt={alt || 'Generated image'} />
  ),
}

export function ResponseSection({ title, content }: ResponseSectionProps) {
  return (
    <section className="assistant-section-card">
      {title && <h2 className="assistant-section-title">{title}</h2>}
      <div className="assistant-markdown">
        <ReactMarkdown remarkPlugins={[remarkGfm, remarkLineBreaks]} components={markdownComponents}>
          {content}
        </ReactMarkdown>
      </div>
    </section>
  )
}
