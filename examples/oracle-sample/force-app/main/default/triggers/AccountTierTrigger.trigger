trigger AccountTierTrigger on Account (before insert, before update) {
    AccountTierService.applyTiers(Trigger.new);
}
