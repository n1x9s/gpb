CREATE TABLE initiative_observers (
 initiative_id uuid NOT NULL REFERENCES initiatives(id), user_id text NOT NULL,
 PRIMARY KEY(initiative_id,user_id)
);
CREATE TABLE delegations (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), from_id text NOT NULL, to_id text NOT NULL,
 role text NOT NULL CHECK(role IN ('validator','reader','lead','admin')),
 scope text NOT NULL, start_at timestamptz NOT NULL, end_at timestamptz NOT NULL,
 timezone text NOT NULL, reason text NOT NULL, revoked_at timestamptz,
 created_at timestamptz NOT NULL DEFAULT now(),
 CHECK(from_id<>to_id AND start_at<end_at)
);
CREATE INDEX delegation_recipient_active ON delegations(to_id,role,scope,start_at,end_at) WHERE revoked_at IS NULL;

CREATE FUNCTION gpb_can_review(actor text, reviewer text, department text) RETURNS boolean
 LANGUAGE sql STABLE AS $$
 SELECT reviewer<>'' AND (actor=reviewer OR EXISTS (
  SELECT 1 FROM delegations d WHERE d.to_id=actor AND d.from_id=reviewer
  AND d.role='validator' AND d.scope=department AND d.revoked_at IS NULL
  AND d.start_at<=statement_timestamp() AND statement_timestamp()<d.end_at))
 $$;

CREATE FUNCTION gpb_is_observer(initiative uuid, actor text) RETURNS boolean
 LANGUAGE sql STABLE AS $$
 SELECT EXISTS(SELECT 1 FROM initiative_observers o WHERE o.initiative_id=initiative AND o.user_id=actor)
 OR EXISTS (
  SELECT 1 FROM initiatives i JOIN delegations d ON d.scope=i.department
  WHERE i.id=initiative AND d.to_id=actor AND d.role='reader' AND d.revoked_at IS NULL
  AND d.start_at<=statement_timestamp() AND statement_timestamp()<d.end_at AND
  (d.from_id=i.created_by OR d.from_id=i.reviewer_id OR EXISTS (
    SELECT 1 FROM initiative_observers o WHERE o.initiative_id=i.id AND o.user_id=d.from_id)))
 $$;

CREATE FUNCTION gpb_manages(actor text, department text) RETURNS boolean
 LANGUAGE sql STABLE AS $$
 SELECT EXISTS(SELECT 1 FROM delegations d WHERE d.to_id=actor AND d.role='admin' AND d.scope='workspace'
   AND d.revoked_at IS NULL AND d.start_at<=statement_timestamp() AND statement_timestamp()<d.end_at)
 OR (department<>'' AND EXISTS(SELECT 1 FROM directions x WHERE x.name=department AND x.active
    AND (x.lead=actor OR EXISTS(SELECT 1 FROM delegations d WHERE d.to_id=actor AND d.from_id=x.lead
      AND d.role='lead' AND d.scope=department AND d.revoked_at IS NULL AND d.start_at<=statement_timestamp() AND statement_timestamp()<d.end_at))))
 $$;
