import { Row, Checkbox, Spacer, Button } from "mygo/ui"

export interface Todo {
  id: number
  title: string
  done: boolean
}

interface TodoRowProps {
  item: Todo
  onToggle: (id: number) => void
  onRemove: (id: number) => void
}

export function TodoRow(props: TodoRowProps) {
  return (
    <Row
      style={{
        width: "fill",
        align: "center",
        padding: [6, 8],
        radius: 6,
        gap: 8,
        hover: { background: "surfaceHover" },
      }}
    >
      <Checkbox
        checked={props.item.done}
        label={props.item.title}
        onChange={() => props.onToggle(props.item.id)}
      />
      <Spacer />
      <Button
        label={`Delete ${props.item.title}`}
        onClick={() => props.onRemove(props.item.id)}
      >
        ×
      </Button>
    </Row>
  )
}
