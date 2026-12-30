export interface Place {
  ID: string
  Name: string
  Address: string
  Location: string
  City: string
  CityCode?: string
  Label: string
  Mode: string
  Strategy: number | null
  Rating: number
  Cost: number
  Category?: string
  CategoryGroup?: string
  BusinessArea?: string
  Features?: string
  OpenHours?: string
  Floor?: string
  Facilities?: string
}

export interface IntercityPreferences {
  IntercityMode?: 'highspeed' | 'train' | 'flight' | 'coach'
  TransferMode?: 'transit' | 'taxi'
}

export interface Participant {
  id: number
  name: string
  avatar: string
}

export interface Account extends Participant {
  username: string
}

export interface User extends Account {
  email: string
  places: Place[]
  intercity: IntercityPreferences
  place_visibility: string
  org_invite_mode: string
  friend_request_mode: string
  friend_place_visible: boolean
  default_guest_edit_places?: boolean
  default_guest_remove_guests?: boolean
  quota: number
  caps: Record<string, number>
  usage: Record<string, number>
}

export interface SharedPlace {
  place?: Place
  has_place: boolean
  place_visibility?: string
  friend_place_visible?: boolean
}

export interface Member extends Account, SharedPlace {
  role: string
}

export interface Organization {
  id: number
  name: string
  owner: number
  role: string
  members: Member[]
}

export type Friend = Account & SharedPlace
export type FriendRequest = Account & { created: number }
export type FriendCandidate = Account & { relation: string }
export type InviteCandidate = Account & { status: string }

export interface EventSummary {
  id: number
  org: number
  title: string
  owner: number
  starts: string
  visibility: string
  count: number
  participants: Participant[]
}

export interface PublicEvent {
  id: number
  title: string
  starts: string
  location: string
  details: string
  contact: string
  organizer_name: string
  organization_name: string
}

export interface AISettings {
  URL: string
  Key: string
  Model: string
  SuggestModel: string
  Models: string[]
  Prompts: Record<string, string>
}

export interface UsageRecord extends Account {
  user_id: number
  time: number
  day: string
  model: string
  remaining: number
  quota: number
}

export interface AppState {
  uid: number
  admin: boolean
  needs_password_setup: boolean
  users: User[]
  orgs: Organization[]
  events: EventSummary[]
  public_events: PublicEvent[]
  public_places: (Participant & { place: Place })[]
  friends: Friend[]
  friend_requests: { incoming: FriendRequest[]; outgoing: FriendRequest[] }
  ai: AISettings
}

export interface SearchOptions {
  brand?: string
  keyword: string
  keywords?: string[]
  count: number
  sort: string
  minRating: number
  minRatingExclusive: boolean
  minCost: number
  minCostExclusive: boolean
  maxCost: number
  maxCostExclusive: boolean
  traffic: boolean
  departure: string
  reuse: boolean
}

export type ManualOptions = Partial<Record<keyof SearchOptions, boolean>>

export interface Guest {
  ID: number
  Name: string
  Avatar: string
  Place: Place
  Intercity: IntercityPreferences
}

export interface Route {
  User: number
  Mode: string
  Seconds: number
  Meters: number
  Summary: string
  Intercity?: string
  PreferenceNote?: string
  Path: string
  Error: string
}

export interface Candidate {
  Place: Place
  Routes: Route[]
  Missing: number
  Mean: number
  Worst: number
  Variance: number
}

export interface Plan {
  ID: number
  Stale: boolean
  Creator: Participant
  Options: Partial<SearchOptions>
  Preview: string
  Title: string
  Count: number
  Created: number
  Updated: number
}

export type ChatPreferences = Partial<Record<'taste' | 'avoid' | 'facilities' | 'area' | 'occasion', string>>
export type ChatIntent = 'search' | 'refine' | 'sort' | 'compare' | 'followup' | 'refresh'

export interface ChatTurn {
  plan: number
  intent?: ChatIntent
  venueOrder?: string[]
  followups?: string[]
  preferences?: ChatPreferences
  id?: number
  uid: number
  avatar: string
  name: string
  question: string
  answer: string
  model: string
  time: number
  local?: boolean
  localId?: string
  preferenceChanges?: ChatPreferences
}

export interface EventDetail {
  ID: number
  Org: number
  Owner: number
  Revision: number
  Title: string
  Starts: string
  Visibility: string
  Details: string
  Location: string
  Contact: string
  Guests: Guest[]
  Result: {
    Options: Partial<SearchOptions>
    Center: string
    Venues: Place[]
    Candidates: Candidate[]
  } | null
  ActivePlan: number
  Sort: string
  CurrentPlan: number
  CanSetCurrentPlan: boolean
  AllowGuestEditPlaces: boolean
  CanEditOthersPlaces: boolean
  AllowGuestRemoveGuests: boolean
  CanRemoveGuests: boolean
  Plans: Plan[]
  Stale: boolean
  Chats: ChatTurn[]
  Preferences?: ChatPreferences
}

export interface Toast {
  id: number
  message: string
  type: string
}

export type Navigate = (name: string, id?: number | string) => void
export type CreateEvent = (preset?: string, friendIds?: number[]) => void
export type Notify = (message: string, type?: string) => void
export type Refresh = (silent?: boolean) => Promise<AppState | null>
export type PageProps = { state: AppState; refresh: Refresh; notify: Notify }
export type DialogProps = { open: boolean; onClose: () => void }
