// TypeScript declarations for MyGo TSX native UI applications.
// Provides global JSX types plus ambient modules "mygo/ui", "mygo/app", and base "mygo/go".

declare namespace JSX {
  type Element = any;
  interface ElementChildrenAttribute {
    children: {};
  }
  interface IntrinsicElements {
    column: import("mygo/ui").ContainerProps;
    row: import("mygo/ui").ContainerProps;
    box: import("mygo/ui").ContainerProps;
    div: import("mygo/ui").ContainerProps;
    view: import("mygo/ui").ContainerProps;
    canvas: import("mygo/ui").ContainerProps;
    zstack: import("mygo/ui").ContainerProps;
    scrollview: import("mygo/ui").ScrollViewProps;
    spacer: import("mygo/ui").CommonProps;
    divider: import("mygo/ui").CommonProps;
    text: import("mygo/ui").TextProps;
    span: import("mygo/ui").TextProps;
    button: import("mygo/ui").ButtonProps;
    primarybutton: import("mygo/ui").ButtonProps;
    badge: import("mygo/ui").TextProps;
    link: import("mygo/ui").LinkProps;
    spinner: import("mygo/ui").CommonProps;
    progressbar: import("mygo/ui").ProgressProps;
    meter: import("mygo/ui").MeterProps;
    textinput: import("mygo/ui").TextInputProps;
    input: import("mygo/ui").TextInputProps;
    searchfield: import("mygo/ui").TextInputProps;
    numberinput: import("mygo/ui").NumberInputProps;
    checkbox: import("mygo/ui").CheckboxProps;
    switch: import("mygo/ui").SwitchProps;
    toggle: import("mygo/ui").SwitchProps;
    slider: import("mygo/ui").SliderProps;
    select: import("mygo/ui").SelectProps;
    tabs: import("mygo/ui").ChoiceProps;
    segmented: import("mygo/ui").ChoiceProps;
    [elemName: string]: any;
  }
}

declare module "mygo/ui" {
  export type Accessor<T> = () => T;
  export type Setter<T> = (value: T | ((prev: T) => T)) => T;
  export type Signal<T> = [Accessor<T>, Setter<T>];
  export type MaybeSignal<T> = T | Accessor<T> | Signal<T>;

  export type Length = number | "fill" | "auto" | "min-content" | "max-content" | "fit-content" | `${number}%` | `${number}px`;
  export type Edges = number | [number, number] | [number, number, number, number];
  export type Corners = number | [number, number, number, number];
  export type Alignment = "start" | "center" | "end" | "stretch" | "between" | "around" | "evenly";
  export type ColorToken =
    | "transparent" | "background" | "surface" | "surfaceHover" | "surfacePressed"
    | "border" | "borderStrong" | "text" | "textMuted" | "accent" | "accentHover"
    | "accentPressed" | "accentText" | "danger" | "warning" | "success"
    | "selection" | "focus" | "scrollbar" | "inverse" | "inverseText" | "white" | "black"
    | (string & {});

  export interface BoxShadow {
    x?: number;
    y?: number;
    blur?: number;
    spread?: number;
    color?: ColorToken;
    inset?: boolean;
  }

  export interface Style {
    width?: Length;
    height?: Length;
    minWidth?: Length;
    maxWidth?: Length;
    minHeight?: Length;
    maxHeight?: Length;
    size?: Length;
    aspectRatio?: number;
    padding?: Edges;
    paddingX?: number;
    paddingY?: number;
    paddingTop?: number;
    paddingRight?: number;
    paddingBottom?: number;
    paddingLeft?: number;
    margin?: Edges | "auto";
    marginX?: number | "auto";
    marginY?: number | "auto";
    marginTop?: number | "auto";
    marginRight?: number | "auto";
    marginBottom?: number | "auto";
    marginLeft?: number | "auto";
    gap?: number;
    gapX?: number;
    gapY?: number;
    direction?: "vertical" | "horizontal" | "column" | "row" | "stacked";
    align?: Alignment;
    justify?: Alignment;
    alignSelf?: Alignment;
    alignContent?: Alignment;
    justifyItems?: Alignment;
    justifySelf?: Alignment;
    grow?: number;
    shrink?: number;
    noShrink?: boolean;
    basis?: Length;
    wrap?: boolean;
    reverse?: boolean;
    order?: number;
    position?: "relative" | "absolute";
    top?: Length;
    right?: Length;
    bottom?: Length;
    left?: Length;
    insets?: Length;
    zIndex?: number;
    overflow?: "visible" | "clip" | "hidden" | "scroll" | "scroll-x" | "scroll-both";
    background?: ColorToken;
    bg?: ColorToken;
    color?: ColorToken;
    textColor?: ColorToken;
    borderColor?: ColorToken;
    borderWidth?: Edges;
    borderStyle?: "solid" | "dashed";
    radius?: Corners;
    borderRadius?: Corners;
    opacity?: number;
    blur?: number;
    cursor?: "default" | "pointer" | "text" | "move" | "not-allowed" | "crosshair" | "grab" | "grabbing" | "none";
    invisible?: boolean;
    collapse?: boolean;
    shadow?: BoxShadow;
    font?: string;
    fontFamily?: string;
    fontSize?: number;
    fontWeight?: number | "thin" | "light" | "regular" | "normal" | "medium" | "semibold" | "bold" | "black";
    italic?: boolean;
    underline?: boolean;
    strikethrough?: boolean;
    lineHeight?: number;
    letterSpacing?: number;
    textAlign?: Alignment;
    noWrap?: boolean;
    maxLines?: number;
    ellipsis?: boolean | string;
    singleLine?: boolean;
    placeholderColor?: ColorToken;
    selectionColor?: ColorToken;
    caretColor?: ColorToken;
    rotate?: number;
    scale?: number;
    scaleX?: number;
    scaleY?: number;
    translate?: [number, number];
    origin?: [number, number];
    columnSpan?: number;
    rowSpan?: number;
    columnStart?: number;
    rowStart?: number;
    hover?: Style;
    pressed?: Style;
    active?: Style;
    focused?: Style;
    focusVisible?: Style;
    focusWithin?: Style;
    disabled?: Style;
    checked?: Style;
    invalid?: Style;
    groupHover?: Style;
    groupPressed?: Style;
    enter?: Style;
    exit?: Style;
  }

  export type CompiledStyle = { readonly __compiledStyle: unique symbol };
  export type StyleProp = Style | CompiledStyle | false | null | undefined | StyleProp[];

  export interface Rect {
    x: number;
    y: number;
    width: number;
    height: number;
  }

  export interface DrawTextOptions {
    color?: ColorToken;
    fontSize?: number;
    fontWeight?: number | "thin" | "light" | "regular" | "normal" | "medium" | "semibold" | "bold" | "black";
    font?: string;
    maxWidth?: number;
  }

  export interface Path {
    reset(): Path;
    moveTo(x: number, y: number): Path;
    lineTo(x: number, y: number): Path;
    quadTo(cx: number, cy: number, x: number, y: number): Path;
    cubeTo(c1x: number, c1y: number, c2x: number, c2y: number, x: number, y: number): Path;
    circle(cx: number, cy: number, radius: number): Path;
    close(): Path;
    cap(style: "round" | "butt" | "square"): Path;
    join(style: "round" | "miter" | "bevel"): Path;
    miterLimit(limit: number): Path;
    dash(offset: number, lengths: number[]): Path;
    fillRule(rule: "nonzero" | "evenodd"): Path;
    trim(from: number, to: number): Path;
    contains(x: number, y: number): boolean;
    bounds(): Rect;
  }

  export interface Painter {
    fill(x: number, y: number, w: number, h: number, color: ColorToken, radius?: number): void;
    border(x: number, y: number, w: number, h: number, color: ColorToken, width: number, radius?: number): void;
    strokeDashed(x: number, y: number, w: number, h: number, color: ColorToken, radius: number, width: number): void;
    shadow(x: number, y: number, w: number, h: number, radius: number, ox: number, oy: number, blur: number, spread: number, color: ColorToken): void;
    insetShadow(x: number, y: number, w: number, h: number, radius: number, ox: number, oy: number, blur: number, spread: number, color: ColorToken): void;
    fillCircle(cx: number, cy: number, radius: number, color: ColorToken): void;
    strokeCircle(cx: number, cy: number, radius: number, width: number, color: ColorToken): void;
    line(x0: number, y0: number, x1: number, y1: number, width: number, color: ColorToken): void;
    polyline(points: [number, number][], width: number, color: ColorToken): void;
    fillPath(path: Path, color: ColorToken): void;
    strokePath(path: Path, width: number, color: ColorToken): void;
    text(str: string, x: number, y: number, opts?: DrawTextOptions): void;
    clip(x: number, y: number, w: number, h: number, radius: number, fn: () => void): void;
    clipPath(path: Path, fn: () => void): void;
    animationFrame(): void;
    repaintNext(): void;
    repaintAfter(ms: number): void;
    hovered(): boolean;
    pressed(): boolean;
    disabled(): boolean;
    scale(): number;
    now(): number;
  }

  export interface ElementRef {
    focus(): void;
    repaint(): void;
    bounds(): Rect;
    scrollTo(x: number, y: number): void;
  }

  export interface PointerEvent {
    x: number;
    y: number;
    button: number;
    clicks: number;
    kind: number;
  }

  export interface KeyEvent {
    key: string;
    repeat: boolean;
    shift: boolean;
    ctrl: boolean;
    alt: boolean;
    cmd: boolean;
  }

  export interface ScrollEvent {
    x: number;
    y: number;
    dx: number;
    dy: number;
  }

  export interface CommonProps {
    style?: StyleProp;
    disabled?: boolean;
    label?: string;
    key?: string;
    tooltip?: string;
    focusable?: boolean;
    autoFocus?: boolean;
    selectable?: boolean;
    readOnly?: boolean;
    passThrough?: boolean;
    ref?: (el: ElementRef) => void;
    onClick?: () => void;
    onHover?: (inElement: boolean) => void;
    onPress?: (down: boolean) => void;
    onFocus?: (focused: boolean) => void;
    onFocusLeave?: () => void;
    onPointer?: (ev: PointerEvent) => void;
    onPointerMove?: (x: number, y: number) => void;
    onKey?: (ev: KeyEvent) => boolean | void;
    onKeyUp?: (ev: KeyEvent) => boolean | void;
    onScroll?: (ev: ScrollEvent) => boolean | void;
    onDraw?: (p: Painter, rect: Rect) => void;
  }

  export interface ContainerProps extends CommonProps {
    children?: any;
  }
  export interface ScrollViewProps extends ContainerProps {
    scrollbars?: boolean;
  }
  export interface TextProps extends CommonProps {
    children?: any;
  }
  export interface ButtonProps extends CommonProps {
    children?: any;
  }
  export interface LinkProps extends CommonProps {
    url?: string;
    href?: string;
    children?: any;
  }
  export interface ProgressProps extends CommonProps {
    value: number;
  }
  export interface MeterProps extends CommonProps {
    value: number;
    min?: number;
    max?: number;
  }
  export interface AvatarProps extends CommonProps {
    name?: string;
  }
  export interface TextInputProps extends CommonProps {
    value?: MaybeSignal<string>;
    placeholder?: string;
    password?: boolean;
    multiline?: boolean;
    maxLength?: number;
    onChange?: (value: string) => void;
    onSubmit?: (value: string) => void;
  }
  export interface NumberInputProps extends CommonProps {
    value?: MaybeSignal<number>;
    min?: number;
    max?: number;
    step?: number;
    onChange?: (value: number) => void;
  }
  export interface CheckboxProps extends CommonProps {
    checked?: MaybeSignal<boolean>;
    onChange?: (checked: boolean) => void;
    children?: string;
  }
  export interface SwitchProps extends CommonProps {
    on?: MaybeSignal<boolean>;
    checked?: MaybeSignal<boolean>;
    value?: MaybeSignal<boolean>;
    onChange?: (on: boolean) => void;
    children?: string;
  }
  export interface RadioProps extends CommonProps {
    selected?: MaybeSignal<string>;
    value: string;
    children?: string;
  }
  export interface SliderProps extends CommonProps {
    value?: MaybeSignal<number>;
    min?: number;
    max?: number;
    step?: number;
    onChange?: (value: number) => void;
  }
  export interface RatingProps extends CommonProps {
    value?: MaybeSignal<number>;
    max?: number;
    onChange?: (value: number) => void;
  }
  export interface SelectProps extends CommonProps {
    value?: MaybeSignal<string>;
    selected?: MaybeSignal<string>;
    options: string[];
    onChange?: (value: string) => void;
  }
  export interface ChoiceProps extends CommonProps {
    selected?: MaybeSignal<number>;
    value?: MaybeSignal<number>;
    labels?: string[];
    options?: string[];
    fillEqually?: boolean;
    onChange?: (index: number) => void;
  }
  export interface DialogProps extends ContainerProps {
    open: MaybeSignal<boolean>;
  }
  export interface ShowProps {
    when: any;
    fallback?: any;
    children?: any;
  }
  export interface ForProps<T> {
    each: readonly T[];
    key?: (item: T, index: number) => string | number;
    children: (item: T, index: Accessor<number>) => any;
  }
  export interface ListRow {
    index(): number;
    selected(): boolean;
  }
  export interface ListProps<T> extends CommonProps {
    each: readonly T[];
    key?: (item: T, index: number) => string | number;
    rowHeight?: number;
    estimatedRowHeight?: number;
    overscan?: number;
    onActivate?: (item: T, index: number) => void;
    children: (item: T, row: ListRow) => any;
  }

  export function Column(props: ContainerProps): JSX.Element;
  export function Row(props: ContainerProps): JSX.Element;
  export function Box(props: ContainerProps): JSX.Element;
  export function Canvas(props: ContainerProps): JSX.Element;
  export function ZStack(props: ContainerProps): JSX.Element;
  export function ScrollView(props: ScrollViewProps): JSX.Element;
  export function Spacer(props?: CommonProps): JSX.Element;
  export function Divider(props?: CommonProps): JSX.Element;
  export function Text(props: TextProps): JSX.Element;
  export function Button(props: ButtonProps): JSX.Element;
  export function PrimaryButton(props: ButtonProps): JSX.Element;
  export function Badge(props: TextProps): JSX.Element;
  export function Link(props: LinkProps): JSX.Element;
  export function Spinner(props?: CommonProps): JSX.Element;
  export function ProgressBar(props: ProgressProps): JSX.Element;
  export function Meter(props: MeterProps): JSX.Element;
  export function Avatar(props: AvatarProps): JSX.Element;
  export function TextInput(props: TextInputProps): JSX.Element;
  export function SearchField(props: TextInputProps): JSX.Element;
  export function NumberInput(props: NumberInputProps): JSX.Element;
  export function EditableText(props: TextInputProps): JSX.Element;
  export function Checkbox(props: CheckboxProps): JSX.Element;
  export function Switch(props: SwitchProps): JSX.Element;
  export function Toggle(props: SwitchProps): JSX.Element;
  export function Radio(props: RadioProps): JSX.Element;
  export function RadioGroup(props: ContainerProps): JSX.Element;
  export function Slider(props: SliderProps): JSX.Element;
  export function StepSlider(props: SliderProps): JSX.Element;
  export function Stepper(props: SliderProps): JSX.Element;
  export function Rating(props: RatingProps): JSX.Element;
  export function Select(props: SelectProps): JSX.Element;
  export function Segmented(props: ChoiceProps): JSX.Element;
  export function Tabs(props: ChoiceProps): JSX.Element;
  export function TabPanels(props: { selected?: MaybeSignal<number>; children?: any[] }): JSX.Element;
  export function Accordion(props: ContainerProps): JSX.Element;
  export function AccordionItem(props: ContainerProps & { title: string; open?: MaybeSignal<boolean> }): JSX.Element;
  export function Collapsible(props: ContainerProps & { label?: string; title?: string; open?: MaybeSignal<boolean> }): JSX.Element;
  export function Dialog(props: DialogProps): JSX.Element;
  export function Overlay(props: ContainerProps): JSX.Element;
  export function Sidebar(props: ContainerProps & { selected?: MaybeSignal<string> }): JSX.Element;
  export function SidebarSection(props: ContainerProps & { title: string; open?: MaybeSignal<boolean> }): JSX.Element;
  export function SidebarItem(props: CommonProps & { id: string; label?: string; children?: string }): JSX.Element;
  export function Toolbar(props: ContainerProps): JSX.Element;
  export function Form(props: ContainerProps): JSX.Element;
  export function Field(props: ContainerProps & { label: string }): JSX.Element;
  export function Fieldset(props: ContainerProps & { legend?: string; title?: string }): JSX.Element;
  export function Show(props: ShowProps): JSX.Element;
  export function For<T>(props: ForProps<T>): JSX.Element;
  export function List<T>(props: ListProps<T>): JSX.Element;
  export function Dynamic(props: { children?: any }): JSX.Element;
  export function Fragment(props: { children?: any }): JSX.Element;

  export function createSignal<T>(initial: T): Signal<T>;
  export function createMemo<T>(fn: () => T): Accessor<T>;
  export function createEffect(fn: () => void): void;
  export function batch<T>(fn: () => T): T;
  export function untrack<T>(fn: () => T): T;
  export function onCleanup(fn: () => void): void;
  export function flush(): void;
  export function createStyle(style: Style): CompiledStyle;
  export function createPath(): Path;
  export function onShortcut(shortcut: string, handler: () => void): void;
  export function toast(message: string): void;
  export function toastAction(message: string, label: string, action: () => void): void;
  export function openURL(url: string): void;
  export function useTheme(): "light" | "dark";
  export function setTheme(mode: "light" | "dark"): void;
  export function announce(text: string): void;
  export const clipboard: {
    read(): string;
    write(text: string): void;
  };
}

declare module "mygo/app" {
  export {
    onShortcut, toast, toastAction, openURL, clipboard, useTheme, setTheme, announce,
  } from "mygo/ui";
}

declare module "mygo/go" {
  import type { Signal } from "mygo/ui";
  export function useSignal<T = any>(name: string): Signal<T>;
  export function onEvent<T = any>(event: string, handler: (payload: T) => void): () => void;
  export function emit(event: string, payload?: any): void;
}
