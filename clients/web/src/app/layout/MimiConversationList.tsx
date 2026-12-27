import { Plus } from 'lucide-react';
import type { AIAgentConversation } from '@/lib/api';

type Props = {
  conversations: AIAgentConversation[];
  activeID: string;
  search: string;
  disabled: boolean;
  onSearch: (value: string) => void;
  onSelect: (id: string) => void;
  onNew: () => void;
};

// The conversation column of the full-size Mimi workspace.
export function MimiConversationList({ conversations, activeID, search, disabled, onSearch, onSelect, onNew }: Props) {
  return <nav className="global-mimi__sidebar" aria-label="Conversations">
    <button type="button" className="global-mimi__sidebar-new" onClick={onNew} disabled={disabled}><Plus size={14} /> New chat</button>
    <input type="search" aria-label="Search conversation list" placeholder="Search chats" value={search} onChange={(event) => onSearch(event.target.value)} />
    <ul>
      {conversations.map((item) => <li key={item.id}>
        <button type="button" aria-current={item.id === activeID ? 'true' : undefined} disabled={disabled} onClick={() => onSelect(item.id)}>
          <span dir="auto">{item.title || 'Untitled conversation'}</span>
          <time dateTime={item.updated_at}>{new Date(item.updated_at).toLocaleDateString()}</time>
        </button>
      </li>)}
    </ul>
    {!conversations.length && <p>{search ? 'No matching chats.' : 'No saved chats yet.'}</p>}
  </nav>;
}
