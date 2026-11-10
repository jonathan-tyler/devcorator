# Physical-host manual trials; the runner owns infrastructure and recovery.
try-profile DIR:
    @bash profile-trial/run.sh try-profile {{quote(DIR)}}

finish-profile outcome="unrecorded" note="none":
    @bash profile-trial/run.sh finish-profile --outcome {{quote(outcome)}} --note {{quote(note)}}
