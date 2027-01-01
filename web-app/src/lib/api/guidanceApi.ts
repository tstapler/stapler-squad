import { connectApi } from "./connectApi";
import { createClient } from "@connectrpc/connect";
import { GuidanceRequestService } from "@/gen/session/v1/guidance_request_pb";
import { create } from "@bufbuild/protobuf";
import {
  ListGuidanceRequestsRequestSchema,
  AnswerGuidanceRequestRequestSchema,
  GetGuidanceRequestRequestSchema,
  ListSavedGuidanceAnswersRequestSchema,
  ListAllPendingGuidanceRequestsRequestSchema,
  SubmitAskRequestSchema,
} from "@/gen/session/v1/guidance_request_pb";
import { getConnectTransport } from "@/lib/api/transport";
import { toPlainObject } from "@/lib/api/serialization";

/** One question of a mirrored or structured request (session.v1.GuidanceQuestion). */
export interface PlainGuidanceQuestion {
  question: string;
  header: string;
  multiSelect: boolean;
  options: { label: string; description: string }[];
}

/** A batched ask (session.v1.Ask). The server writes every choice label and effect line. */
export interface PlainAskChoice {
  value: string;
  label: string;
  effect: string;
  /** False for waive, approve and close: never preselected or bulk-accepted. */
  preselectable: boolean;
}

export interface PlainAskQuestion {
  id: string;
  kind: string;
  prompt: string;
  why: string;
  evidence: string;
  recommended: string[];
  criterion?: number;
  choices: PlainAskChoice[];
}

export interface PlainAsk {
  title: string;
  context?: { markdown: string; diff: string; links: string[] };
  questions: PlainAskQuestion[];
}

export interface PlainAskAnswer {
  questionId: string;
  choices: string[];
  text: string;
  comment: string;
}

export interface PlainAskEffect {
  questionId: string;
  /** "none" | "pending" | "applied" | "refused" */
  status: string;
  reason: string;
}

export interface PlainGuidanceRequest {
  id: string;
  scope: string;
  itemId?: string;
  sessionUuid: string;
  questionText: string;
  questionType: string;
  options: string[];
  answer: string;
  status: string;
  createdAt: Record<string, unknown> | undefined;
  answeredAt: Record<string, unknown> | undefined;
  /** Live-question and delivery fields (ADR-003); absent on rows an older server sent. */
  source?: string;
  askerSessionUuid?: string;
  questions?: PlainGuidanceQuestion[];
  deliveryRoute?: string;
  deliveryState?: string;
  deliveryAttempts?: number;
  unacknowledged?: boolean;
  cancelReason?: string;
  sessionEnded?: boolean;
  sessionArchived?: boolean;
  /** 0 or absent for a single-question row; the ask fields below are set otherwise. */
  askVersion?: number;
  ask?: PlainAsk;
  askAnswers?: PlainAskAnswer[];
  askEffects?: PlainAskEffect[];
}

function getClient() {
  return createClient(GuidanceRequestService, getConnectTransport());
}

export const guidanceApi = connectApi.injectEndpoints({
  endpoints: (builder) => ({
    listGuidanceRequests: builder.query<
      { requests: PlainGuidanceRequest[]; pendingCount: number; cap: number },
      { scope: string; scopeKey: string }
    >({
      queryFn: async ({ scope, scopeKey }) => {
        try {
          const client = getClient();
          const req = create(ListGuidanceRequestsRequestSchema, { scope, scopeKey, includeAnswered: true });
          const response = await client.listGuidanceRequests(req);
          const requests = response.requests.map((r) => toPlainObject(r) as unknown as PlainGuidanceRequest);
          return { data: { requests, pendingCount: response.pendingCount, cap: response.cap } };
        } catch (err) {
          const msg = err instanceof Error ? err.message : "Failed to fetch guidance requests";
          return { error: { status: -1, error: msg } };
        }
      },
      providesTags: ["GuidanceRequests"],
    }),
    getGuidanceRequest: builder.query<PlainGuidanceRequest, string>({
      queryFn: async (id) => {
        try {
          const response = await getClient().getGuidanceRequest(create(GetGuidanceRequestRequestSchema, { id }));
          if (!response.request) return { error: { status: -1, error: "Guidance request not found" } };
          return { data: toPlainObject(response.request) as unknown as PlainGuidanceRequest };
        } catch (err) {
          const msg = err instanceof Error ? err.message : "Failed to fetch guidance request";
          return { error: { status: -1, error: msg } };
        }
      },
      providesTags: (_result, _error, id) => [{ type: "GuidanceRequests", id }],
    }),
    listAllPendingGuidanceRequests: builder.query<PlainGuidanceRequest[], void>({
      queryFn: async () => {
        try {
          const response = await getClient().listAllPendingGuidanceRequests(create(ListAllPendingGuidanceRequestsRequestSchema, {}));
          return { data: response.requests.map((r) => toPlainObject(r) as unknown as PlainGuidanceRequest) };
        } catch (err) {
          const msg = err instanceof Error ? err.message : "Failed to fetch pending guidance requests";
          return { error: { status: -1, error: msg } };
        }
      },
      providesTags: ["GuidanceRequests"],
    }),
    listSavedGuidanceAnswers: builder.query<PlainGuidanceRequest[], void>({
      queryFn: async () => {
        try {
          const response = await getClient().listSavedGuidanceAnswers(create(ListSavedGuidanceAnswersRequestSchema, {}));
          return { data: response.requests.map((r) => toPlainObject(r) as unknown as PlainGuidanceRequest) };
        } catch (err) {
          const msg = err instanceof Error ? err.message : "Failed to fetch saved answers";
          return { error: { status: -1, error: msg } };
        }
      },
      providesTags: ["GuidanceRequests"],
    }),
    answerGuidanceRequest: builder.mutation<
      { applied: boolean; notAppliedReason?: string; request?: PlainGuidanceRequest },
      { id: string; answer: string; freeForm?: boolean }
    >({
      queryFn: async ({ id, answer, freeForm }) => {
        try {
          const client = getClient();
          const req = create(AnswerGuidanceRequestRequestSchema, { id, answer, freeForm });
          // applied is false when a losing racer answers an already-answered/cancelled
          // request (server-side dedup guard) — callers must surface that, not treat it
          // as a normal success.
          const response = await client.answerGuidanceRequest(req);
          const request = response.request && (toPlainObject(response.request) as unknown as PlainGuidanceRequest);
          return { data: { applied: response.applied, notAppliedReason: response.notAppliedReason, request } };
        } catch (err) {
          const msg = err instanceof Error ? err.message : "Failed to submit answer";
          return { error: { status: -1, error: msg } };
        }
      },
      invalidatesTags: ["GuidanceRequests"],
    }),
    submitAsk: builder.mutation<
      { applied: boolean; request?: PlainGuidanceRequest; results: PlainAskEffect[] },
      { id: string; answers: PlainAskAnswer[] }
    >({
      queryFn: async ({ id, answers }) => {
        try {
          const response = await getClient().submitAsk(create(SubmitAskRequestSchema, { id, answers }));
          const request = response.request && (toPlainObject(response.request) as unknown as PlainGuidanceRequest);
          const results = response.results.map((r) => toPlainObject(r) as unknown as PlainAskEffect);
          return { data: { applied: response.applied, request, results } };
        } catch (err) {
          const msg = err instanceof Error ? err.message : "Failed to submit answers";
          return { error: { status: -1, error: msg } };
        }
      },
      invalidatesTags: ["GuidanceRequests"],
    }),
  }),
});

export const {
  useListGuidanceRequestsQuery,
  useAnswerGuidanceRequestMutation,
  useSubmitAskMutation,
  useGetGuidanceRequestQuery,
  useListSavedGuidanceAnswersQuery,
  useListAllPendingGuidanceRequestsQuery,
} = guidanceApi;
