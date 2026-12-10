import {
  Column, Row, Text, Button, PrimaryButton, TextInput, Badge, Divider,
  ScrollView, Spacer, Show, For,
  createSignal, createMemo, createStyle, onShortcut, setTheme, useTheme,
} from "mygo/ui"
import { TodoService, useSignal, wordCount } from "mygo/go"
import { TodoRow, type Todo } from "./TodoRow"

const pageStyle = createStyle({
  width: "fill",
  height: "fill",
  padding: 20,
  gap: 16,
  background: "background",
})

const cardStyle = createStyle({
  width: "fill",
  padding: 16,
  gap: 12,
  radius: 10,
  background: "surface",
  borderWidth: 1,
  borderColor: "border",
})

// Exported TypeScript function that Go can call directly via tsx.Call[string](app, "formatSummary", ...).
export function formatSummary(done: number, total: number): string {
  if (total === 0) return "No tasks yet"
  return `${done}/${total} completed (${Math.round((done / total) * 100)}%)`
}

export default function App() {
  // Shared reactive signal owned by Go (`tsx.BindSignal(app, "counter", counter)`).
  const [count, setCount] = useSignal<number>("counter")

  // Local fine-grained reactive signals (backed directly by MyGo's native reactive graph).
  const [todos, setTodos] = createSignal<Todo[]>(TodoService.list())
  const [draft, setDraft] = createSignal("")
  const [status, setStatus] = createSignal("")

  const isDark = () => useTheme() === "dark"

  const remaining = createMemo(() => todos().filter(t => !t.done).length)
  const doneCount = createMemo(() => todos().length - remaining())
  const draftWords = createMemo(() => wordCount(draft()))

  onShortcut("Up", () => setCount(n => n + 1))
  onShortcut("Down", () => setCount(n => n - 1))

  const addTodo = () => {
    const title = draft().trim()
    if (!title) return
    setTodos(TodoService.add(title))
    setDraft("")
  }

  const toggleTodo = (id: number) => setTodos(TodoService.toggle(id))
  const removeTodo = (id: number) => setTodos(TodoService.remove(id))

  const toggleTheme = () => {
    setTheme(isDark() ? "light" : "dark")
  }

  const checkSummaryAsync = async () => {
    const text = await TodoService.summary()
    setStatus(text)
  }

  return (
    <Column style={pageStyle}>
      <Row style={{ width: "fill", align: "center", gap: 8 }}>
        <Text style={{ fontSize: 22, fontWeight: "bold" }}>MyGo TSX</Text>
        <Badge>{remaining()} left</Badge>
        <Spacer />
        <Button onClick={toggleTheme}>{isDark() ? "Light" : "Dark"}</Button>
      </Row>

      <Column style={cardStyle}>
        <Row style={{ width: "fill", align: "center", gap: 12 }}>
          <Text style={{ fontSize: 13, color: "textMuted" }}>Shared Go Signal</Text>
          <Spacer />
          <Text style={{ fontSize: 28, fontWeight: "bold" }}>{count()}</Text>
          <Button label="Decrement" style={{ width: 36 }} onClick={() => setCount(n => n - 1)}>−</Button>
          <PrimaryButton label="Increment" style={{ width: 36 }} onClick={() => setCount(n => n + 1)}>+</PrimaryButton>
        </Row>
      </Column>

      <Column style={[cardStyle, { grow: 1 }]}>
        <Row style={{ width: "fill", gap: 8 }}>
          <TextInput
            value={draft}
            placeholder="Add a task..."
            label="New task"
            style={{ grow: 1 }}
            onSubmit={addTodo}
          />
          <PrimaryButton disabled={draft().trim().length === 0} onClick={addTodo}>Add</PrimaryButton>
        </Row>

        <Show when={draftWords() > 0}>
          <Text style={{ fontSize: 12, color: "textMuted" }}>
            {draftWords()} {draftWords() === 1 ? "word" : "words"} (counted in Go)
          </Text>
        </Show>

        <Divider />

        <ScrollView style={{ grow: 1, width: "fill" }}>
          <Column style={{ width: "fill", gap: 6 }}>
            <For each={todos()} key={item => item.id}>
              {(item) => (
                <TodoRow item={item} onToggle={toggleTodo} onRemove={removeTodo} />
              )}
            </For>
          </Column>
        </ScrollView>

        <Divider />

        <Row style={{ width: "fill", align: "center", gap: 8 }}>
          <Text style={{ fontSize: 12, color: "textMuted" }}>
            {formatSummary(doneCount(), todos().length)}
          </Text>
          <Spacer />
          <Button onClick={checkSummaryAsync}>Async Go Check</Button>
        </Row>

        <Show when={status() !== ""}>
          <Text style={{ fontSize: 12, color: "accent" }}>{status()}</Text>
        </Show>
      </Column>
    </Column>
  )
}
