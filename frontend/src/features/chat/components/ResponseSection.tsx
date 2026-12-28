import {
  Children,
  cloneElement,
  isValidElement,
  type ComponentProps,
} from 'react'
import ReactMarkdown from 'react-markdown'
import remarkGfm from 'remark-gfm'
import { CodeBlock } from './CodeBlock'

type MarkdownNode = {
  type: string
  value?: string
  children?: MarkdownNode[]
}

interface ResponseSectionProps {
  title: string | null
  content: string
}

interface MarkdownCodeProps extends ComponentProps<'code'> {
  isBlock?: boolean
}

function MarkdownCode({ className, children, isBlock = false, ...props }: MarkdownCodeProps) {
  if (!isBlock) {
    return <code className={className} {...props}>{children}</code>
  }
  const language = className?.match(/language-([^\s]+)/)?.[1] ?? ''
  const source = String(children).replace(/\n$/, '')
  return <CodeBlock key={`${language}:${source}`} language={language} source={source} />
}

function MarkdownPre({ children }: ComponentProps<'pre'>) {
  const child = Children.only(children)
  if (isValidElement<MarkdownCodeProps>(child)) {
    return cloneElement(child, { isBlock: true })
  }
  return <pre>{children}</pre>
}

function GeneratedImage({ src, alt }: { src?: string; alt?: string }) {
  if (!src) {
    return null
  }
  const imageID = src.split('/').filter(Boolean).pop() ?? 'generated-image'
  return (
    <figure className="generated-image-card">
      <img className="generated-image" src={src} alt={alt || 'Generated image'} />
      <figcaption>
        <a href={src} download={`${imageID}.png`}>
          Download image
        </a>
      </figcaption>
    </figure>
  )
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
    <GeneratedImage src={typeof src === 'string' ? src : undefined} alt={alt} />
  ),
  code: MarkdownCode,
  pre: MarkdownPre,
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
