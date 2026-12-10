# Vocabulary

Words as this project uses them.

- **Orbit**: this app (formerly Growth Portal). The repository, Go module and image are all `orbit`.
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
- **Users** (access): the people an admin has given access to Orbit, each with one **role**. Signing in
  isn't enough on its own (docs/adr/0009).
  - **Viewer**: sees the dashboard.
  - **Operator**: also runs Refresh data.
  - **Admin**: also manages access on the Access page.
- **Hand-over**: an admin making someone else admin and stepping down, in one step.
- **Access change**: adding, removing, changing a role, handing over or appointing; each is one entry
  in the **audit log**, which can't be edited.
- **Appoint-admin**: the one-time command that gives an environment its first admin.
- **Dashboard**: a page of the frontend showing demographics.
