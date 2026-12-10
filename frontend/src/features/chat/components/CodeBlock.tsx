import { useState } from 'react'
import Prism from 'prismjs'
import 'prismjs/components/prism-clike'
import 'prismjs/components/prism-c'
import 'prismjs/components/prism-cpp'
import 'prismjs/components/prism-go'
import 'prismjs/components/prism-java'
import 'prismjs/components/prism-javascript'
import 'prismjs/components/prism-markup'
import 'prismjs/components/prism-python'
import 'prismjs/components/prism-typescript'
import 'prismjs/components/prism-css'
import { getErrorMessage } from '../../../shared/api/ApiError'
import { executeCode } from '../api/codeExecutionApi'
import type {
  CodeExecutionResult,
  ExecutionLanguage,
  ExecutionStatus,
} from '../model/execution'

interface CodeBlockProps {
  source: string
  language: string
}

type ResultTab = 'output' | 'errors'

const languageAliases: Record<string, ExecutionLanguage | undefined> = {
  go: 'go',
  golang: 'go',
  py: 'python',
  python: 'python',
  js: 'javascript',
  javascript: 'javascript',
  node: 'javascript',
}

const languageLabels: Record<string, string> = {
  go: 'Go',
  golang: 'Go',
  py: 'Python',
  python: 'Python',
  js: 'JavaScript',
  javascript: 'JavaScript',
  node: 'JavaScript',
  ts: 'TypeScript',
  typescript: 'TypeScript',
  cpp: 'C++',
  'c++': 'C++',
  java: 'Java',
  html: 'HTML',
  css: 'CSS',
}

const prismLanguages: Record<string, string> = {
  go: 'go',
  golang: 'go',
  py: 'python',
  python: 'python',
  js: 'javascript',
  javascript: 'javascript',
  node: 'javascript',
  ts: 'typescript',
  typescript: 'typescript',
  cpp: 'cpp',
  'c++': 'cpp',
  java: 'java',
  html: 'markup',
  css: 'css',
}

function highlight(source: string, language: string): string {
  const grammarName = prismLanguages[language.toLowerCase()]
  const grammar = grammarName ? Prism.languages[grammarName] : undefined
  if (!grammar) {
    return source.replace(/[&<>"']/g, (character) => {
      const entities: Record<string, string> = {
        '&': '&amp;',
        '<': '&lt;',
        '>': '&gt;',
        '"': '&quot;',
        "'": '&#39;',
      }
      return entities[character]
    })
  }
  return Prism.highlight(source, grammar, grammarName)
}

function executionStatusLabel(status: ExecutionStatus): string {
  switch (status) {
    case 'completed':
      return 'Completed'
    case 'failed':
      return 'Failed'
    case 'timeout':
      return 'Timed out'
  }
}

function memoryLabel(memoryUsageBytes: number | null): string {
  if (memoryUsageBytes === null) {
    return 'Not sampled'
  }
  const megabytes = memoryUsageBytes / (1024 * 1024)
  return `${new Intl.NumberFormat(undefined, { maximumFractionDigits: 1 }).format(megabytes)} MB`
}

export function CodeBlock({ source, language }: CodeBlockProps) {
  const [editedSource, setEditedSource] = useState(source)
  const [isEditing, setIsEditing] = useState(false)
  const [isRunning, setIsRunning] = useState(false)
  const [copyStatus, setCopyStatus] = useState<'idle' | 'copied' | 'error'>('idle')
  const [activeTab, setActiveTab] = useState<ResultTab>('output')
  const [result, setResult] = useState<CodeExecutionResult | null>(null)
  const [requestError, setRequestError] = useState<string | null>(null)
  const supportedLanguage = languageAliases[language.toLowerCase()]
  const label = languageLabels[language.toLowerCase()] ?? (language || 'Code')
  const highlightedSource = highlight(editedSource, language)
  const status = isRunning ? 'running' : result?.status ?? (requestError ? 'failed' : 'idle')

  async function copyCode() {
    try {
      await navigator.clipboard.writeText(editedSource)
      setCopyStatus('copied')
    } catch {
      setCopyStatus('error')
    }
  }

  async function runCode() {
    if (!supportedLanguage || isRunning) {
      return
    }
    setIsRunning(true)
    setResult(null)
    setRequestError(null)
    setActiveTab('output')
    try {
      const executionResult = await executeCode({
        language: supportedLanguage,
        source: editedSource,
      })
      setResult(executionResult)
      if (executionResult.stderr || executionResult.status !== 'completed') {
        setActiveTab('errors')
      }
    } catch (error) {
      setRequestError(getErrorMessage(error))
      setActiveTab('errors')
    } finally {
      setIsRunning(false)
    }
  }

  function updateSource(value: string) {
    setEditedSource(value)
    setResult(null)
    setRequestError(null)
    setActiveTab('output')
  }

  return (
    <div className="code-execution-block">
      <div className="code-block-toolbar" data-copy-exclude="true">
        <span className="code-block-language">{label}</span>
        <div className="code-block-actions">
          <button type="button" onClick={() => void copyCode()}>
            {copyStatus === 'copied' ? 'Copied' : 'Copy'}
          </button>
          <button type="button" onClick={() => setIsEditing((editing) => !editing)}>
            {isEditing ? 'Done' : 'Edit code'}
          </button>
          {supportedLanguage && (
            <button
              className="code-run-button"
              type="button"
              disabled={isRunning}
              onClick={() => void runCode()}
            >
              {isRunning ? 'Running…' : 'Run code'}
            </button>
          )}
        </div>
      </div>
      {copyStatus === 'error' && (
        <p className="code-copy-error" role="alert">
          Could not copy code. Check clipboard permissions.
        </p>
      )}
      {isEditing ? (
        <textarea
          className="code-editor"
          aria-label={`Edit ${label} code`}
          spellCheck={false}
          value={editedSource}
          onChange={(event) => updateSource(event.currentTarget.value)}
        />
      ) : (
        <pre className="code-block-source">
          <code dangerouslySetInnerHTML={{ __html: highlightedSource }} />
        </pre>
      )}
      {status !== 'idle' && (
        <section className="code-execution-result" aria-live="polite">
          <div className="execution-result-heading">
            <span className={`execution-status execution-status-${status}`}>
              {isRunning ? 'Running' : requestError ? 'Failed' : result ? executionStatusLabel(result.status) : 'Failed'}
            </span>
            {result && (
              <dl className="execution-details">
                <div>
                  <dt>Duration</dt>
                  <dd>{result.durationMillis} ms</dd>
                </div>
                <div>
                  <dt>Exit code</dt>
                  <dd>{result.exitCode ?? '—'}</dd>
                </div>
                <div>
                  <dt>Memory</dt>
                  <dd>{memoryLabel(result.memoryUsageBytes)}</dd>
                </div>
                <div>
                  <dt>Execution ID</dt>
                  <dd title={result.executionId}>{result.executionId.slice(0, 8)}</dd>
                </div>
              </dl>
            )}
          </div>
          {!isRunning && (
            <>
              <div className="execution-result-tabs" role="tablist" aria-label="Execution result">
                <button
                  type="button"
                  role="tab"
                  aria-selected={activeTab === 'output'}
                  onClick={() => setActiveTab('output')}
                >
                  Output
                </button>
                <button
                  type="button"
                  role="tab"
                  aria-selected={activeTab === 'errors'}
                  onClick={() => setActiveTab('errors')}
                >
                  Errors
                  {result?.stderr ? <span className="execution-error-count">1</span> : null}
                </button>
              </div>
              <pre className="execution-result-content" role="tabpanel">
                {requestError
                  ? activeTab === 'errors' ? requestError : 'No output.'
                  : activeTab === 'output'
                    ? result?.stdout || 'No output.'
                    : result?.stderr || 'No errors.'}
              </pre>
              {activeTab === 'output' && result?.stdoutTruncated && (
                <p className="execution-truncated-note">Output was truncated at the configured limit.</p>
              )}
              {activeTab === 'errors' && result?.stderrTruncated && (
                <p className="execution-truncated-note">Error output was truncated at the configured limit.</p>
              )}
            </>
          )}
        </section>
      )}
    </div>
  )
}
