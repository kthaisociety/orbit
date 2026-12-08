# Vocabulary

Words as this project uses them.

- **Growth Portal**: this app; **Orbit** to its users (the product name). The repository, Go module, API
  and configuration keep the name growth-portal.
- **Luma**: the event and community platform KTHAIS runs its calendar on.
- **luma-service**: the KTHAIS service that talks to Luma. This app's only source of Luma data.
- **Community tier**: the Luma membership tier the growth team analyses. Configured in luma-service.
- **Member**: a person with an approved membership in the Community tier.
- **Registration question**: a question asked when joining the tier, e.g. graduation year or areas of
  interest.
- **Answer**: a member's answer to a question; a list of values (several for multi-select).
- **Demographics**: the counts of members per category across all members, e.g. 40 members graduating
  in 2027. The only thing the API returns about members.
- **Managed tag**: a Luma tag the tagging sync assigns, `<Prefix>: <value>` with prefix `Field`,
  `University`, `Graduation`, `Gender`, `Interest` or `Profile`. Demographics count these.
- **Missing registration data**: the `Profile: Missing registration data` tag, for members who joined
  before the current registration form. Not the same as **untagged**: no managed tag yet.
- **User**: the person signed in.
- **Dev user**: the simulated user every request is signed in as, for local development only.
- **Refresh data**: bringing the managed Luma tags in line with members' registration answers, then
  reloading the dashboard. A **dry run** works out the changes and writes nothing.
- **Allowlist**: who may use Orbit (`ORBIT_ALLOWED_EMAILS`), and who may also refresh the Luma tags
  (`ORBIT_SYNC_EMAILS`). Signing in through identity-service isn't enough on its own.
- **Dashboard**: a page of the frontend showing demographics.
