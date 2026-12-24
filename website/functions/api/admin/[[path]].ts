import { api, type Env } from "../../../server/api"
import { GitHub } from "../../../server/github"
export const onRequest = ({ request, env }: { request: Request; env: Env }) =>
  api(request, env, new GitHub(env))
