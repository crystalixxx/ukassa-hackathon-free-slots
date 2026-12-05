import { useEffect, useRef, useState, type FormEvent } from 'react';

type Offer = { id: string; time: string; total: number };
type Message = { role: 'guest' | 'assistant'; text: string };
type Conversation = {
  messages: Message[];
  offers: Offer[];
  waiting: boolean;
  booking?: { offer: Offer; paid: boolean };
};

const storageKey = 'freeslot.guest-demo.v1';
const deposit = 1000;
const friday = { id: 'friday', time: 'Пятница, 19:30', total: 5000 };
const firstRequest = 'Хотим вдвоём на гончарный круг в будни после семи, до 6 000 ₽ за двоих.';
const alternativeRequest = 'Посмотри субботу после четырёх до 5 500 ₽ за двоих. Если дороже, оставь пятницу.';
const initial: Conversation = {
  messages: [{ role: 'assistant', text: 'Здравствуйте! Расскажите, на какое занятие хотите попасть, когда вам удобно и сколько вас будет. Можно указать бюджет.' }],
  offers: [],
  waiting: false,
};

function loadConversation(): Conversation {
  try {
    const saved = localStorage.getItem(storageKey);
    return saved ? JSON.parse(saved) : initial;
  } catch {
    return initial;
  }
}

const rubles = (amount: number) => new Intl.NumberFormat('ru-RU', {
  style: 'currency', currency: 'RUB', maximumFractionDigits: 0,
}).format(amount);

export function GuestChat() {
  const [conversation, setConversation] = useState(loadConversation);
  const [draft, setDraft] = useState('');
  const [saturdayPrice, setSaturdayPrice] = useState(5400);
  const end = useRef<HTMLDivElement>(null);
  const input = useRef<HTMLTextAreaElement>(null);
  const { messages, waiting, offers, booking } = conversation;

  useEffect(() => {
    try {
      localStorage.setItem(storageKey, JSON.stringify(conversation));
    } catch {
      // The chat remains usable when browser storage is unavailable.
    }
    end.current?.scrollIntoView({ block: 'nearest' });
  }, [conversation]);

  function send(event: FormEvent) {
    event.preventDefault();
    const text = draft.trim();
    if (!text) return;

    let next = { ...conversation };
    let reply: string;
    if (booking && /оплат|сч[её]т|брон|за нами/i.test(text)) {
      reply = booking.paid ? 'Демо-оплата подтверждена. Оба места за вами.' : 'Демо-счёт ещё ожидает оплаты. Откройте его в карточке брони ниже.';
    } else if (offers.length && /суббот/i.test(text)) {
      const match = text.match(/до\s+([\d\s\u00a0]+)(?=₽|руб|за|[.,]|$)/i);
      const budget = match ? Number(match[1].replace(/\s/g, '')) : undefined;
      if (!budget) {
        reply = 'Какой бюджет на субботу за двоих? Пятничное предложение пока действует.';
      } else if (saturdayPrice <= budget) {
        next.offers = [friday, { id: 'saturday', time: 'Суббота, 16:30', total: saturdayPrice }];
        reply = 'В субботу в 16:30 есть два места. Пятница по-прежнему доступна. Выберите удобный вариант.';
      } else {
        next.offers = [friday];
        reply = 'В субботу два места стоят ' + rubles(saturdayPrice) + ', это выше вашего бюджета. Пятничное предложение остаётся доступным.';
      }
    } else if (!waiting && !offers.length && !booking && /гончар/i.test(text) &&
      /дв[аое]|2\s*мест/i.test(text) && /будн/i.test(text) && /(?:19|семи)/i.test(text) &&
      /6\s*000/.test(text)) {
      next.waiting = true;
      reply = 'Записала в лист ожидания: два места на гончарный круг, будни после 19:00, до 6 000 ₽ за двоих. Напишу сюда, когда появится вариант.';
    } else {
      reply = 'В демо доступны заявка на гончарный круг, поиск альтернативы на субботу и проверка оплаты. Используйте пример под полем сообщения.';
    }
    next.messages = [...messages, { role: 'guest', text }, { role: 'assistant', text: reply }];
    setConversation(next);
    setDraft('');
  }

  function showCancellation() {
    setConversation({ ...conversation, waiting: false, offers: [friday], messages: [
      ...messages, { role: 'assistant', text: 'На гончарный круг освободились два места в пятницу. Могу предложить их вам.' },
    ] });
  }

  return (
    <main className="shell">
      <header className="masthead">
        <div className="brand"><span aria-hidden="true">✳</span> Свободное место</div>
        <span className="mode">Демо</span>
      </header>

      <section className="layout" aria-label="Гостевой чат">
        <aside className="intro">
          <p className="studio">Гончарная студия</p>
          <h1>Место на занятие, когда вам удобно</h1>
          <p>Оставьте пожелания в чате. Когда освободятся подходящие места, здесь появится предложение.</p>
          <details className="controls">
            <summary>Управление демо</summary>
            <label>Цена субботы за двоих
              <select value={saturdayPrice} onChange={(e) => setSaturdayPrice(Number(e.target.value))}>
                <option value={5400}>5 400 ₽</option>
                <option value={5800}>5 800 ₽</option>
              </select>
            </label>
            <button type="button" className="secondary" onClick={() => {
              setConversation(initial);
              setDraft('');
              setSaturdayPrice(5400);
            }}>Начать заново</button>
          </details>
        </aside>

        <div className="chat">
          <header className="chat-heading">
            <span className="avatar" aria-hidden="true">✳</span>
            <div><h2>Помощник по записи</h2><p>Гончарный круг</p></div>
          </header>
          <div className="history" role="log" aria-label="История переписки" aria-live="polite" tabIndex={0}>
            {messages.map((message, index) => (
              <div className={'bubble ' + message.role} key={index}>{message.text}</div>
            ))}
            {waiting && <button className="secondary" onClick={showCancellation}>Имитировать освобождение двух мест</button>}
            {offers.map((offer) => (
              <article className="card" key={offer.id}>
                <strong>{offer.time}</strong>
                <p>2 места · {rubles(offer.total)} за двоих</p>
                <button onClick={() => setConversation({
                  ...conversation, offers: [], booking: { offer, paid: false },
                })}>Забронировать · предоплата {rubles(deposit)}</button>
              </article>
            ))}
            {booking && <article className="card">
              <strong>{booking.paid ? 'Бронь подтверждена в демо' : 'Места в демо-резерве'}</strong>
              <p>{booking.offer.time} · 2 места · {rubles(booking.offer.total)}</p>
              <p>{booking.paid ? 'Предоплата в демо' : 'Предоплата'} {rubles(deposit)}</p>
              {!booking.paid && <button onClick={() => setConversation({
                ...conversation, booking: { ...booking, paid: true },
              })}>Имитировать оплату</button>}
            </article>}
            <div ref={end} />
          </div>
          <form className="composer" onSubmit={send}>
            <div className="compose-row">
              <textarea ref={input} aria-label="Сообщение" placeholder="Напишите, когда вам удобно…" rows={2}
                maxLength={1000} value={draft} onChange={(e) => setDraft(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing) {
                    e.preventDefault();
                    e.currentTarget.form?.requestSubmit();
                  }
                }} />
              <button type="submit" disabled={!draft.trim()}>Отправить</button>
            </div>
            {!waiting && <button type="button" className="example" onClick={() => {
              setDraft(booking ? 'Я оплатил. За нами места?' : offers.length ? alternativeRequest : firstRequest);
              input.current?.focus();
            }}>{booking ? 'Спросить об оплате' : offers.length ? 'Пример запроса на субботу' : 'Подставить пример заявки'}</button>}
          </form>
        </div>
      </section>
    </main>
  );
}
