export type User = {
  id: number;
  login: string;
  email: string;
  role: 'USER' | 'ADMIN';
  status: 'ACTIVE' | 'BLOCKED';
};

export type Session = { user: User; csrf_token: string; token: string; expires_in: number };
export type Credentials = { login: string; password: string };
export type ProfileUpdate = { login?: string; email?: string; password?: string; current_password?: string };

export type Topic = { id: number; name: string };
export type Photo = { id: number; url: string; is_main: boolean; position: number };
export type LotInput = { topic_id: number; title: string; description: string };
export type LotSummary = LotInput & {
  id: number;
  seller_id: number;
  status: 'DRAFT' | 'ON_AUCTION' | 'SOLD' | 'UNSOLD';
  created_at: string;
};
export type Lot = LotSummary & { photos: Photo[]; auction: AuctionSummary | null };

export type AuctionInput = {
  start_price: number;
  min_step: number;
  deposit_amount: number;
  starts_at: string;
  ends_at: string;
};
export type AuctionSummary = AuctionInput & {
  id: number;
  lot_id: number;
  status: 'SCHEDULED' | 'ACTIVE' | 'FINISHED' | 'NO_BIDS';
  current_price: number;
  leader_id: number | null;
  created_at: string;
};
export type Bid = {
  id: number;
  user_id: number;
  login: string;
  amount: number;
  method: 'AUTO' | 'MANUAL';
  created_at: string;
};
export type Auction = AuctionSummary & { bids: Bid[]; server_time: string };
export type BidResult = Omit<AuctionSummary, 'created_at'> & { seller_id: number };
export type AutobidInput = { initial_amount: number; max_amount: number };
export type Autobid = AutobidInput & { id: number; participation_id: number; created_at: string };

export type DepositStatus = 'PENDING' | 'PAID' | 'REFUNDED' | 'FORFEITED';
export type Deposit = {
  id: number;
  participation_id: number;
  auction_id: number;
  user_id: number;
  amount: number;
  status: DepositStatus;
  created_at: string;
};
export type Payment = {
  id: string;
  amount: number;
  currency: 'RUB';
  status: DepositStatus;
  payment_url: string;
  mode: 'mock' | 'http';
};

export type Deal = {
  id: number;
  auction_id: number;
  seller_id: number;
  buyer_id: number;
  title: string;
  amount: number;
  status: 'AWAITING_PAYMENT' | 'PAID' | 'SHIPPED' | 'RECEIVED' | 'CLOSED' | 'FORFEITED';
  payment_due_at: string;
  paid_at: string | null;
  address: string | null;
  tracking_number: string | null;
  delivered_at: string | null;
  review: string | null;
  created_at: string;
};
export type Notice = {
  id: number;
  user_id: number;
  event_id: number;
  event_type: string;
  title: string;
  body: string;
  payload: { lot_id?: number; auction_id?: number; deal_id?: number; amount?: number; ends_at?: string; status?: string };
  created_at: string;
  read_at: string | null;
};
export type Subscriptions = { topics: Topic[]; lots: LotSummary[] };
export type PageParams = { limit: number; offset: number };
