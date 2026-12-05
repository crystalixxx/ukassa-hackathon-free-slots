import { createRoot } from 'react-dom/client';
import { GuestChat } from './features/chat/GuestChat';
import './features/chat/chat.css';

createRoot(document.getElementById('root')!).render(<GuestChat />);
