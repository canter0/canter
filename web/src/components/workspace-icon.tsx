import type { ComponentProps } from "react";
import {
  Activity, ArrowRight, ArrowUp, ArrowUpRight, Attachment, Bell, Blocks, Bookmark, Bot, Box,
  Boxes, Check, ChevronDown, ChevronRight, CircleHelp, Clock3, CloudServer, CodeXml, Copy,
  CreditCard, Customize, Edit, File, Folder, Gauge, Gear, GitBranch, Globe, House, Inbox, Layers, LayoutGrid,
  LockKeyhole, Maximize2, MessageCircle, MessageSquare, Minimize2, Monitor, More, PanelLeft, Plus, Profile,
  ReceiptText, Reply, Search, Server, Settings2, SlidersHorizontal, SquarePen, SquareTerminal, Trash,
  Workflow, X,
} from "./ui-icons";

// Route and tool metadata use these stable names. The visible glyphs are
// shared with their corresponding controls on the page.
const icons = {
  sandboxTerminal: SquareTerminal,
  sandboxCollection: Boxes,
  workflowCheck: Workflow,
  reply: Reply,
  home: House,
  overview: LayoutGrid,
  newChat: SquarePen,
  wrens: MessageSquare,
  more: More,
  edit: Edit,
  trash: Trash,
  lock: LockKeyhole,
  changes: GitBranch,
  expand: Maximize2,
  collapse: Minimize2,
  plus: Plus,
  apps: Blocks,
  activity: Activity,
  agent: Bot,
  settings: Settings2,
  panel: PanelLeft,
  arrow: ArrowUp,
  right: ArrowRight,
  external: ArrowUpRight,
  globe: Globe,
  copy: Copy,
  check: Check,
  close: X,
  terminal: CodeXml,
  search: Search,
  chevron: ChevronRight,
  down: ChevronDown,
  attachment: Attachment,
  folder: Folder,
  file: File,
  message: MessageCircle,
  profile: Profile,
  plans: CreditCard,
  invoice: ReceiptText,
  usage: Gauge,
  inbox: Inbox,
  bell: Bell,
  clock: Clock3,
  help: CircleHelp,
  gear: Gear,
  tuning: SlidersHorizontal,
  desktop: Monitor,
  stack: Layers,
  cloudServer: CloudServer,
  serverStack: Server,
  sandbox: Box,
  pipeline: Workflow,
  bookmark: Bookmark,
  customize: Customize,
} as const;

export type WorkspaceIconName = keyof typeof icons;

export function WorkspaceIcon({ name, ...props }: ComponentProps<typeof House> & { name: WorkspaceIconName }) {
  const Icon = icons[name];
  return <Icon size={18} {...props} />;
}
