"""Publish UTC month-to-date VNIC traffic and OCI account totals."""
import json
import time
import urllib.request
from datetime import datetime, timedelta, timezone
from decimal import Decimal
from pathlib import Path

import oci


def metadata(path):
    request = urllib.request.Request("http://169.254.169.254/opc/v2/" + path,
                                     headers={"Authorization": "Bearer Oracle"})
    with urllib.request.urlopen(request, timeout=5) as response:
        return json.load(response)


def billing_summary(signer, start, end):
    client = oci.usage_api.UsageapiClient({}, signer=signer, timeout=(5, 20))
    # The daily range has an exclusive end. Request actual usage through today.
    request = oci.usage_api.models.RequestSummarizedUsagesDetails(
        tenant_id=signer.tenancy_id, time_usage_started=start,
        time_usage_ended=end.replace(hour=0, minute=0) + timedelta(days=1),
        granularity="DAILY", is_aggregate_by_time=True, query_type="COST",
        group_by=["skuPartNumber"])
    rows = oci.pagination.list_call_get_all_results(client.request_summarized_usages, request).data
    costs = [row for row in rows if row.computed_amount is not None]
    result = {}
    currencies = {row.currency for row in costs}
    if len(currencies) == 1 and None not in currencies:
        result["currency"] = currencies.pop()
        result["amount"] = float(sum(Decimal(str(row.computed_amount)) for row in costs))
    # B93455 is the public egress tier for APAC, Japan and South America.
    usage = [row.computed_quantity for row in rows if row.sku_part_number == "B93455"]
    if usage and None not in usage:
        result["egressGB"] = sum(usage)
    return result


def collect():
    compartment = metadata("instance/")["compartmentId"]
    vnic = metadata("vnics/")[0]["vnicId"]
    signer = oci.auth.signers.InstancePrincipalsSecurityTokenSigner()
    client = oci.monitoring.MonitoringClient({}, signer=signer, timeout=(5, 15))
    # Leave two minutes for OCI to publish the most recent samples.
    end = datetime.now(timezone.utc).replace(second=0, microsecond=0) - timedelta(minutes=2)
    hour = end.replace(minute=0)
    start = hour.replace(day=1, hour=0)
    snapshot = {"since": start.isoformat(), "updatedAt": end.isoformat(), "partial": False}
    for field, metric in (("outbound", "VnicToNetworkBytes"), ("inbound", "VnicFromNetworkBytes")):
        total = 0
        # OCI timestamps mark interval ends. Use whole hours, then finish with minutes.
        for left, right, interval, step in ((start, hour, "1h", 3600), (hour, end, "1m", 60)):
            if left == right:
                continue
            query = oci.monitoring.models.SummarizeMetricsDataDetails(
                namespace="oci_vcn", start_time=left, end_time=right, resolution=interval,
                query=f'{metric}[{interval}]{{resourceId = "{vnic}"}}.sum()')
            series, = client.summarize_metrics_data(compartment, query).data
            points = [p for p in series.aggregated_datapoints if left < p.timestamp <= right]
            if not points:
                raise ValueError("No traffic data")
            if len(points) * step != (right - left).total_seconds():
                snapshot["partial"] = True
            total += sum(p.value for p in points)
        snapshot[field] = int(total)
    try:
        snapshot["billing"] = billing_summary(signer, start, end)
    except Exception as error:
        # A billing outage or missing permission must not interrupt VNIC monitoring.
        print("OCI billing update failed:", type(error).__name__, getattr(error, "code", ""))
    temp = Path("/data/traffic.tmp")
    temp.write_text(json.dumps(snapshot))
    temp.replace("/data/traffic.json")


if __name__ == "__main__":
    while True:
        try:
            collect()
        except Exception as error:
            # Retain the last successful sample and keep SDK request details out of logs.
            print("OCI traffic update failed:", type(error).__name__, getattr(error, "code", ""))
        time.sleep(900)
