using System.Security.Cryptography;
using Codexpulse.Core.V1;
using CodexPulse.CoreClient;
using Google.Protobuf;
using Grpc.Core;

namespace CodexPulse.AppSupport;

public enum ApiCredentialAction { Idle, Saving, Applied, ReadbackConfirmed, Unknown, Unavailable }

// Runtime-scoped state contains configuration flags and business responses only.
// Secrets are method-local and never enter a draft, query cache or preference.
// Go Helper hot-reloads credentials in memory and emits settings/quota invalidations,
// so updates read back status and refresh data without restarting the Helper.
public sealed class ApiSubscriptionsController : IDisposable
{
    private readonly FeatureClient client;
    private readonly Func<QueryContext> context;
    private int mutating;
    private long epoch;
    private bool disposed;
    public QuerySlot<APICredentialStatusResponse> Credentials { get; } = new();
    public QuerySlot<APISubscriptionsCurrentResponse> Current { get; } = new();
    public ApiCredentialAction Action { get; private set; }
    public bool Busy => Volatile.Read(ref mutating) != 0;
    public event Action? Changed;
    public ApiSubscriptionsController(FeatureClient client, Func<QueryContext> context)
    {
        this.client=client;this.context=context;
        Credentials.Changed+=Notify;Current.Changed+=Notify;
    }
    private void Notify(){if(!disposed)Changed?.Invoke();}
    private QueryContext Scope()=>context() with { Provider="", Generation=epoch };
    private Task<APICredentialStatusResponse> ReadStatus()
    {
        var request=new APICredentialStatusRequest();
        return client.QueryAsync("APICredentialStatus",request,Scope(),["api_credentials","settings"],
            (core,d,ct)=>core.APICredentialStatusAsync(request,deadline:d,cancellationToken:ct),force:true);
    }
    public Task ReloadStatusAsync()=>Busy || disposed?Task.CompletedTask:Credentials.LoadAsync(epoch,_=>ReadStatus());
    public async Task ReloadAsync()
    {
        if(Busy || disposed)return;
        await Task.WhenAll(ReloadStatusAsync(),LoadData());
    }
    private Task LoadData()
    {
        var request=new APISubscriptionsCurrentRequest{EvaluatedAtMs=DateTimeOffset.Now.ToUnixTimeMilliseconds()};
        return Current.LoadAsync(epoch,ct=>client.QueryAsync("APISubscriptionsCurrent",request,Scope(),["api_credentials","api_subscriptions","settings","quota"],
            (core,d,c)=>core.APISubscriptionsCurrentAsync(request,deadline:d,cancellationToken:c),ct,true),ApiSubscriptionPresentation.Kind);
    }
    public void ResetConnection(){epoch++;client.Invalidate("api_credentials");client.Invalidate("api_subscriptions");Current.Clear();Credentials.Clear();}
    public async Task UpdateAsync(string service,byte[] secret,bool delete=false)
    {
        UpdateAPICredentialRequest? request=null;
        try
        {
            if(service is not ("deepseek" or "opencode_go") || (!delete && secret.Length is <1 or >4096) || (delete && secret.Length!=0))throw new ArgumentException("api_credential_invalid");
            if(disposed || Interlocked.CompareExchange(ref mutating,1,0)!=0)return;
            Action=ApiCredentialAction.Saving;epoch++;Current.Clear();Credentials.Clear();client.Invalidate("api_credentials");client.Invalidate("api_subscriptions");Notify();
            request=new(){Service=service};if(delete)request.Delete=true;else request.Secret=ByteString.CopyFrom(secret);
            CryptographicOperations.ZeroMemory(secret);
            MutationResult<APICredentialStatusResponse> result;
            try { result=await client.MutateAsync((core,d,ct)=>core.UpdateAPICredentialAsync(request,deadline:d,cancellationToken:ct)); }
            finally { request.ClearAction(); }
            if(disposed)return;
            var status=await ReadStatus();
            if(disposed)return;
            await Credentials.LoadAsync(epoch,_=>Task.FromResult(status));
            var configured=Configured(service,status);
            Action=result.Outcome==MutationOutcome.Unknown
                ?delete && !configured?ApiCredentialAction.ReadbackConfirmed:ApiCredentialAction.Unknown
                :configured!=delete?ApiCredentialAction.Applied:ApiCredentialAction.Unknown;
            await LoadData();
        }
        catch(Exception error)when(error is RpcException or IOException){if(!disposed)Action=ApiCredentialAction.Unavailable;}
        finally
        {
            request?.ClearAction();CryptographicOperations.ZeroMemory(secret);
            if(request is not null){Interlocked.Exchange(ref mutating,0);Notify();}
        }
    }
    public static bool Configured(string service,APICredentialStatusResponse value)=>service=="deepseek"?value.DeepSeekConfigured:service=="opencode_go" && value.OpenCodeGoConfigured;
    public void Cancel(){if(!Busy){Current.Cancel();Credentials.Cancel();}}
    public void Dispose(){disposed=true;Credentials.Dispose();Current.Dispose();Changed=null;}
}
