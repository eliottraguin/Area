/** Refusals that belong to a step but to none of its fields. */
export default function IssueList({ messages }: { messages: string[] }) {
  return messages.map((message) => (
    // Focusable, so that a refused save can bring the reader here.
    <p key={message} role="alert" tabIndex={-1} data-issue>
      {message}
    </p>
  ))
}
