// tsx-app demonstrates writing a MyGo native UI application in TSX powered by
// moejs (pure Go, zero cgo, zero webview, zero virtual DOM).
//
//	go run ./examples/tsx-app
package main

import (
	"context"
	"fmt"
	"log"
	"strings"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/tsx"
	"github.com/egoist/mygo/ui"
)

// Todo is a task item shared between Go and TSX with zero JSON boilerplate.
type Todo struct {
	ID    int    `json:"id"`
	Title string `json:"title"`
	Done  bool   `json:"done"`
}

// TodoService is a Go service called directly from TSX via `import { TodoService } from "mygo/go"`.
type TodoService struct {
	mu     sync.Mutex
	nextID int
	items  []Todo
}

func newTodoService() *TodoService {
	return &TodoService{
		nextID: 3,
		items: []Todo{
			{ID: 1, Title: "Write native UI in TSX", Done: true},
			{ID: 2, Title: "Call Go at near-native speed", Done: false},
		},
	}
}

func (s *TodoService) List() []Todo {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Todo, len(s.items))
	copy(out, s.items)
	return out
}

func (s *TodoService) Add(title string) ([]Todo, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return nil, fmt.Errorf("title cannot be empty")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.items = append(s.items, Todo{ID: s.nextID, Title: title})
	s.nextID++
	out := make([]Todo, len(s.items))
	copy(out, s.items)
	return out, nil
}

func (s *TodoService) Toggle(id int) []Todo {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.items {
		if s.items[i].ID == id {
			s.items[i].Done = !s.items[i].Done
			break
		}
	}
	out := make([]Todo, len(s.items))
	copy(out, s.items)
	return out
}

func (s *TodoService) Remove(id int) []Todo {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.items[:0]
	for _, it := range s.items {
		if it.ID != id {
			out = append(out, it)
		}
	}
	s.items = out
	cp := make([]Todo, len(s.items))
	copy(cp, s.items)
	return cp
}

// Summary demonstrates an async Go method (leading context.Context runs on a
// goroutine and returns a JS Promise without blocking the UI thread).
func (s *TodoService) Summary(ctx context.Context) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	done := 0
	for _, it := range s.items {
		if it.Done {
			done++
		}
	}
	return fmt.Sprintf("%d of %d tasks done", done, len(s.items)), nil
}

func newApp() (*tsx.App, *ui.Signal[int], *TodoService) {
	// Configured once in mygo.json ("tsx": {"dir": "app", "entry": "App.tsx"}).
	app := tsx.New()

	svc := newTodoService()
	counter := ui.NewSignal(0)

	app.Bind(svc)
	tsx.BindSignal(app, "counter", counter)
	tsx.BindFunc1(app, "wordCount", func(s string) int {
		return len(strings.Fields(s))
	})

	return app, counter, svc
}

func main() {
	app, _, _ := newApp()
	mygo.App.WhenReady(func() {
		mygo.NewWindow(mygo.WindowOptions{
			Title:   "MyGo TSX",
			Width:   520,
			Height:  560,
			Content: app.View(),
		})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
